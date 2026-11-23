// SPDX-License-Identifier: Apache-2.0

// Package modbus is a client.Transport (spec §32.3) over Modbus RTU (serial)
// and Modbus TCP, backed by github.com/simonvetter/modbus. Offsets are 0-based
// wire addresses (spec §7.1). Requests larger than one PDU are chunked here so
// callers can read or write any register span.
package modbus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	mb "github.com/simonvetter/modbus"
)

// Mode selects the wire protocol.
type Mode string

const (
	RTU Mode = "rtu"
	TCP Mode = "tcp"
)

// Single-PDU caps (FC03/FC04 read, FC16 write).
const (
	maxReadWords  = 125
	maxWriteWords = 123
)

// Config describes one Modbus connection. Port/Baud/DataBits/Parity/StopBits
// apply to RTU; Addr ("host:port", port defaults to 502) applies to TCP.
type Config struct {
	Mode     Mode
	Port     string // serial device, e.g. /dev/cu.usbserial-1410 or COM3
	Baud     uint
	DataBits uint   // default 8
	Parity   string // "none" (default), "even", "odd"
	StopBits uint   // default 1
	Addr     string
	UnitID   uint8
	Timeout  time.Duration // per request; default 1s
}

// String is a one-line human summary, e.g. "/dev/ttyUSB0 9600 8N1 unit 1".
func (c Config) String() string {
	if c.Mode == TCP {
		return fmt.Sprintf("%s unit %d", c.tcpAddr(), c.UnitID)
	}
	p := "N"
	switch strings.ToLower(c.Parity) {
	case "even":
		p = "E"
	case "odd":
		p = "O"
	}
	return fmt.Sprintf("%s %d %d%s%d unit %d", c.Port, c.Baud, c.dataBits(), p, c.stopBits(), c.UnitID)
}

func (c Config) dataBits() uint {
	if c.DataBits == 0 {
		return 8
	}
	return c.DataBits
}

func (c Config) stopBits() uint {
	if c.StopBits == 0 {
		return 1
	}
	return c.StopBits
}

func (c Config) tcpAddr() string {
	if c.Addr != "" && !strings.Contains(c.Addr, ":") {
		return c.Addr + ":502"
	}
	return c.Addr
}

func parseParity(s string) (uint, error) {
	switch strings.ToLower(s) {
	case "", "none", "n":
		return mb.PARITY_NONE, nil
	case "even", "e":
		return mb.PARITY_EVEN, nil
	case "odd", "o":
		return mb.PARITY_ODD, nil
	}
	return 0, fmt.Errorf("unknown parity %q (none|even|odd)", s)
}

// Transport implements client.Transport. The underlying client serializes
// requests, so one Transport may be shared by concurrent callers.
type Transport struct {
	c   *mb.ModbusClient
	cfg Config
}

// Open connects according to cfg.
func Open(cfg Config) (*Transport, error) {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = time.Second
	}
	conf := &mb.ClientConfiguration{
		Timeout: timeout,
		// The library logs to stdout when no logger is set, which would
		// corrupt a TUI; errors are surfaced through return values instead.
		Logger: log.New(io.Discard, "", 0),
	}
	switch cfg.Mode {
	case RTU:
		if cfg.Port == "" {
			return nil, errors.New("rtu: serial port is required")
		}
		parity, err := parseParity(cfg.Parity)
		if err != nil {
			return nil, err
		}
		baud := cfg.Baud
		if baud == 0 {
			baud = 9600
		}
		conf.URL = "rtu://" + cfg.Port
		conf.Speed = baud
		conf.DataBits = cfg.dataBits()
		conf.Parity = parity
		conf.StopBits = cfg.stopBits()
		cfg.Baud = baud
	case TCP:
		if cfg.Addr == "" {
			return nil, errors.New("tcp: host[:port] is required")
		}
		conf.URL = "tcp://" + cfg.tcpAddr()
	default:
		return nil, fmt.Errorf("unknown mode %q (rtu|tcp)", cfg.Mode)
	}
	c, err := mb.NewClient(conf)
	if err != nil {
		return nil, err
	}
	if err := c.Open(); err != nil {
		return nil, fmt.Errorf("open %s: %w", strings.TrimPrefix(conf.URL, string(cfg.Mode)+"://"), err)
	}
	if err := c.SetUnitId(cfg.UnitID); err != nil {
		c.Close()
		return nil, err
	}
	return &Transport{c: c, cfg: cfg}, nil
}

// Config returns the effective connection settings.
func (t *Transport) Config() Config { return t.cfg }

// Close releases the serial port or TCP connection.
func (t *Transport) Close() error { return t.c.Close() }

func (t *Transport) readRegs(ctx context.Context, off, n uint16, rt mb.RegType) ([]uint16, error) {
	out := make([]uint16, 0, n)
	for n > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q := min(n, maxReadWords)
		part, err := t.c.ReadRegisters(off, q, rt)
		if err != nil {
			return nil, err
		}
		out = append(out, part...)
		off += q
		n -= q
	}
	return out, nil
}

// ReadHolding reads holding registers (FC03).
func (t *Transport) ReadHolding(ctx context.Context, off, n uint16) ([]uint16, error) {
	return t.readRegs(ctx, off, n, mb.HOLDING_REGISTER)
}

// ReadInput reads input registers (FC04).
func (t *Transport) ReadInput(ctx context.Context, off, n uint16) ([]uint16, error) {
	return t.readRegs(ctx, off, n, mb.INPUT_REGISTER)
}

// ReadCoils reads coils (FC01).
func (t *Transport) ReadCoils(ctx context.Context, off, n uint16) ([]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.c.ReadCoils(off, n)
}

// ReadDiscrete reads discrete inputs (FC02).
func (t *Transport) ReadDiscrete(ctx context.Context, off, n uint16) ([]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return t.c.ReadDiscreteInputs(off, n)
}

// WriteHolding writes registers: FC06 for a single word, FC16 otherwise
// (chunked at the single-PDU cap).
func (t *Transport) WriteHolding(ctx context.Context, off uint16, values []uint16) error {
	if len(values) == 1 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return t.c.WriteRegister(off, values[0])
	}
	for len(values) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		n := min(len(values), maxWriteWords)
		if err := t.c.WriteRegisters(off, values[:n]); err != nil {
			return err
		}
		off += uint16(n)
		values = values[n:]
	}
	return nil
}

// WriteCoil writes a single coil (FC05).
func (t *Transport) WriteCoil(ctx context.Context, off uint16, value bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return t.c.WriteCoil(off, value)
}

// IsTimeout reports whether err is a request that got no (valid) answer in
// time, as opposed to a Modbus exception or a local error.
func IsTimeout(err error) bool {
	if errors.Is(err, mb.ErrRequestTimedOut) || errors.Is(err, os.ErrDeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// serialGlobs are the device-node patterns that name serial adapters on
// macOS and Linux. Windows COM ports are not enumerable this way; callers
// should always allow free-text entry.
var serialGlobs = []string{
	"/dev/cu.*",
	"/dev/tty.usb*",
	"/dev/ttyUSB*",
	"/dev/ttyACM*",
	"/dev/ttyAMA*",
	"/dev/serial/by-id/*",
}

// ListSerialPorts returns candidate serial devices, sorted. It never fails;
// an empty result just means nothing matched.
func ListSerialPorts() []string {
	seen := map[string]bool{}
	var out []string
	for _, g := range serialGlobs {
		matches, _ := filepath.Glob(g)
		for _, m := range matches {
			// macOS exposes Bluetooth/debug pseudo-ports that are never a
			// Modbus adapter.
			if strings.Contains(m, "Bluetooth") || strings.HasSuffix(m, "debug-console") {
				continue
			}
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}
