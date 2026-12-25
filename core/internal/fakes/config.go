package fakes

import (
	"context"
	"sync"

	"github.com/vnvr-app/vnvr-desktop/core/internal/drivers"
)

// Device configuration on the fake driver. The
// fake keeps one configuration per driver, not per host: tests add one device
// of a vendor at a time.

var (
	_ drivers.NetworkConfigurer = (*Driver)(nil)
	_ drivers.PortConfigurer    = (*Driver)(nil)
	_ drivers.NameConfigurer    = (*Driver)(nil)
	_ drivers.ChannelTitler     = (*Driver)(nil)
	_ drivers.TimeConfigurer    = (*Driver)(nil)
	_ drivers.Encoder           = (*Driver)(nil)
	_ drivers.PasswordChanger   = (*Driver)(nil)
	_ drivers.Rebooter          = (*Driver)(nil)
)

// FakeConfig is the fake device's configuration and how it behaves on writes.
type FakeConfig struct {
	mu      sync.Mutex
	Net     drivers.NetConfig
	Ports   drivers.PortConfig
	Name    string
	Titles  map[int]string
	Time    drivers.TimeConfig
	Encode  map[int]drivers.EncodeConfig
	Reboots int
	// Moved is set once SetNetwork changed the address: from then on the
	// fake answers only on Net.Address (and its port on Ports.HTTP when set).
	Moved bool
	// IgnoreNetwork makes SetNetwork report success without applying it
	// (a device that keeps its address).
	IgnoreNetwork bool
	// DropOnNetwork makes SetNetwork apply the change and then fail as
	// unreachable, like a device that changes address before answering.
	DropOnNetwork bool
}

// Config returns the fake's configuration, creating a default one.
func (d *Driver) Config() *FakeConfig {
	d.cfgOnce.Do(func() {
		addr := "192.168.1.64"
		if d.VendorName == "dahua" {
			addr = "192.168.1.108"
		}
		d.cfg.Store(&FakeConfig{
			Net:    drivers.NetConfig{Address: addr, Mask: "255.255.255.0", Gateway: "192.168.1.1", DNS1: "192.168.1.1", MAC: "00:00:5e:00:53:01"},
			Ports:  drivers.PortConfig{HTTP: 80, HTTPS: 443, RTSP: 554, SDK: 8000},
			Name:   "FAKE-" + string(d.VendorName),
			Titles: map[int]string{},
			Time:   drivers.TimeConfig{NTPEnabled: true, NTPServer: "pool.ntp.org", NTPPort: 123, NTPIntervalMin: 60, OffsetSec: 7 * 3600, HasOffset: true, HasDST: true},
			Encode: map[int]drivers.EncodeConfig{},
		})
	})
	return d.cfg.Load()
}

// movedAway reports whether t addresses the fake somewhere it is not.
func (d *Driver) movedAway(t drivers.Target) bool {
	c := d.cfg.Load()
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Once its configuration is in use, the fake answers only at its own
	// address, like a real device.
	if t.Host != c.Net.Address {
		return true
	}
	return c.Moved && t.Port != 0 && c.Ports.HTTP != 0 && t.Port != c.Ports.HTTP
}

func (d *Driver) cfgCheck(t drivers.Target) (*FakeConfig, error) {
	if err := d.check(t); err != nil {
		return nil, err
	}
	return d.Config(), nil
}

func (d *Driver) Network(_ context.Context, t drivers.Target) (drivers.NetConfig, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return drivers.NetConfig{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Net, nil
}

func (d *Driver) SetNetwork(_ context.Context, t drivers.Target, n drivers.NetConfig) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.IgnoreNetwork {
		return nil
	}
	mac := c.Net.MAC
	moved := n.Address != c.Net.Address
	c.Net = n
	c.Net.MAC = mac
	if moved {
		c.Moved = true
	}
	if c.DropOnNetwork {
		return drivers.ErrUnreachable
	}
	return nil
}

func (d *Driver) Ports(_ context.Context, t drivers.Target) (drivers.PortConfig, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return drivers.PortConfig{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Ports, nil
}

func (d *Driver) SetPorts(_ context.Context, t drivers.Target, p drivers.PortConfig) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p.HTTP != 0 && p.HTTP != c.Ports.HTTP {
		c.Moved = true
	}
	for _, f := range []struct{ to, from *int }{{&c.Ports.HTTP, &p.HTTP}, {&c.Ports.HTTPS, &p.HTTPS}, {&c.Ports.RTSP, &p.RTSP}, {&c.Ports.SDK, &p.SDK}} {
		if *f.from != 0 {
			*f.to = *f.from
		}
	}
	return nil
}

func (d *Driver) DeviceName(_ context.Context, t drivers.Target) (string, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Name, nil
}

func (d *Driver) SetDeviceName(_ context.Context, t drivers.Target, name string) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Name = name
	return nil
}

func (d *Driver) ChannelTitle(_ context.Context, t drivers.Target, ch int) (string, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return "", err
	}
	if ch < 1 || ch > d.count() {
		return "", drivers.ErrNoChannel
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.Titles[ch]; ok {
		return s, nil
	}
	return "Camera " + itoa(ch), nil
}

func (d *Driver) SetChannelTitle(_ context.Context, t drivers.Target, ch int, title string) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	if ch < 1 || ch > d.count() {
		return drivers.ErrNoChannel
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Titles[ch] = title
	return nil
}

func (d *Driver) TimeConfig(_ context.Context, t drivers.Target) (drivers.TimeConfig, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return drivers.TimeConfig{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Time, nil
}

func (d *Driver) SetTimeConfig(_ context.Context, t drivers.Target, tc drivers.TimeConfig) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Time = tc
	return nil
}

var fakeOptions = drivers.StreamOptions{
	Codecs:      []string{"h264", "h265"},
	Resolutions: []drivers.Size{{W: 3840, H: 2160}, {W: 2560, H: 1440}, {W: 1920, H: 1080}, {W: 1280, H: 720}, {W: 704, H: 576}, {W: 640, H: 360}},
	MaxFPS:      25, MinKbps: 32, MaxKbps: 16384, MaxGOP: 250,
}

func (d *Driver) Encoding(_ context.Context, t drivers.Target, ch int) (drivers.EncodeConfig, error) {
	c, err := d.cfgCheck(t)
	if err != nil {
		return drivers.EncodeConfig{}, err
	}
	if ch < 1 || ch > d.count() {
		return drivers.EncodeConfig{}, drivers.ErrNoChannel
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.Encode[ch]
	if !ok {
		codec := d.Codec
		if codec == "" {
			codec = "h264"
		}
		e = drivers.EncodeConfig{
			Main: drivers.StreamConfig{Codec: codec, Width: 2560, Height: 1440, FPS: 20, BitrateKbps: 4096, BitrateMode: "vbr", GOP: 40},
			Sub:  drivers.StreamConfig{Codec: "h264", Width: 640, Height: 360, FPS: 15, BitrateKbps: 512, BitrateMode: "vbr", GOP: 30},
		}
	}
	mo, so := fakeOptions, fakeOptions
	so.Resolutions = so.Resolutions[4:]
	e.MainOptions, e.SubOptions = &mo, &so
	return e, nil
}

func (d *Driver) SetEncoding(_ context.Context, t drivers.Target, ch int, e drivers.EncodeConfig) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	if ch < 1 || ch > d.count() {
		return drivers.ErrNoChannel
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e.MainOptions, e.SubOptions = nil, nil
	c.Encode[ch] = e
	return nil
}

// ChangePassword changes the fake's password; the old login stops working.
func (d *Driver) ChangePassword(_ context.Context, t drivers.Target, pw string) error {
	if _, err := d.cfgCheck(t); err != nil {
		return err
	}
	d.pwMu.Lock()
	d.Password = pw
	d.pwMu.Unlock()
	return nil
}

func (d *Driver) Reboot(_ context.Context, t drivers.Target) error {
	c, err := d.cfgCheck(t)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Reboots++
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// Edit changes the configuration under its lock, so a test can change it
// while the app is talking to the fake.
func (c *FakeConfig) Edit(f func(c *FakeConfig)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f(c)
}
