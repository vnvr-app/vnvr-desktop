package drivers

import "context"

// Device configuration. Each section is its own
// optional interface, so a driver implements what its API offers and the UI
// hides the rest. A driver may still return ErrUnsupported at run time when a
// particular model lacks the setting (an older firmware, a camera without an
// encoder table).
//
// Setters receive the whole section as read by the getter and then edited by
// the user: fields a driver cannot write are ignored, fields it can write are
// all written. Getters never return secrets.

// NetConfig is the device's main wired IPv4 interface.
type NetConfig struct {
	DHCP    bool   `json:"dhcp"`
	Address string `json:"address"`
	Mask    string `json:"mask"`
	Gateway string `json:"gateway"`
	DNS1    string `json:"dns1"`
	DNS2    string `json:"dns2"`
	// MAC is read-only; shown to the installer, never logged.
	MAC string `json:"mac,omitempty"`
	// MTU is read-only here (0 when not reported).
	MTU int `json:"mtu,omitempty"`
}

// PortConfig are the device's service ports. 0 means "not reported", and a
// setter leaves a 0 port as it is.
type PortConfig struct {
	HTTP  int `json:"http"`
	HTTPS int `json:"https"`
	RTSP  int `json:"rtsp"`
	// SDK is the vendor's own protocol port (Dahua 37777, Hikvision 8000).
	SDK int `json:"sdk"`
}

// TimeConfig is how the device keeps time. The zone is a fixed UTC offset in
// seconds (east positive); DST is a plain on/off where the API has one.
type TimeConfig struct {
	NTPEnabled     bool   `json:"ntpEnabled"`
	NTPServer      string `json:"ntpServer"`
	NTPPort        int    `json:"ntpPort"`
	NTPIntervalMin int    `json:"ntpIntervalMin"`
	OffsetSec      int    `json:"offsetSec"`
	HasOffset      bool   `json:"hasOffset"`
	DST            bool   `json:"dst"`
	HasDST         bool   `json:"hasDst"`
}

// StreamConfig is one encoder stream (main or sub) of a channel.
type StreamConfig struct {
	Codec  string `json:"codec"` // "h264", "h265", "mjpeg"
	Width  int    `json:"width"`
	Height int    `json:"height"`
	FPS    int    `json:"fps"`
	// BitrateKbps is the target (CBR) or the cap (VBR).
	BitrateKbps int    `json:"bitrateKbps"`
	BitrateMode string `json:"bitrateMode"` // "cbr" or "vbr"
	// GOP is the I-frame interval in frames (0 when not reported).
	GOP int `json:"gop"`
}

// Size is a resolution.
type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

// StreamOptions are the values a device accepts for one stream. Empty lists
// and zero limits mean "not reported": the UI then lets the user type a value
// and the device decides.
type StreamOptions struct {
	Codecs      []string `json:"codecs,omitempty"`
	Resolutions []Size   `json:"resolutions,omitempty"`
	MaxFPS      int      `json:"maxFps,omitempty"`
	MinKbps     int      `json:"minKbps,omitempty"`
	MaxKbps     int      `json:"maxKbps,omitempty"`
	MaxGOP      int      `json:"maxGop,omitempty"`
}

// EncodeConfig is a channel's main and sub stream.
type EncodeConfig struct {
	Main StreamConfig `json:"main"`
	Sub  StreamConfig `json:"sub"`
	// Options are filled by the getter when the device reports them.
	MainOptions *StreamOptions `json:"mainOptions,omitempty"`
	SubOptions  *StreamOptions `json:"subOptions,omitempty"`
}

// NetworkConfigurer reads and writes the main network interface. After
// SetNetwork changes the address the device answers on the new one, often
// only after a few seconds or a restart it does on its own.
type NetworkConfigurer interface {
	Network(ctx context.Context, t Target) (NetConfig, error)
	SetNetwork(ctx context.Context, t Target, c NetConfig) error
}

// PortConfigurer reads and writes service ports.
type PortConfigurer interface {
	Ports(ctx context.Context, t Target) (PortConfig, error)
	SetPorts(ctx context.Context, t Target, c PortConfig) error
}

// NameConfigurer reads and writes the device name the device shows in its
// own menus and to other tools (not VNVR's own label).
type NameConfigurer interface {
	DeviceName(ctx context.Context, t Target) (string, error)
	SetDeviceName(ctx context.Context, t Target, name string) error
}

// ChannelTitler reads and writes a channel's title (the name a recorder
// shows for the channel, usually also on the picture). Channels are 1-based.
type ChannelTitler interface {
	ChannelTitle(ctx context.Context, t Target, channel int) (string, error)
	SetChannelTitle(ctx context.Context, t Target, channel int, title string) error
}

// TimeConfigurer reads and writes NTP and the time zone.
type TimeConfigurer interface {
	TimeConfig(ctx context.Context, t Target) (TimeConfig, error)
	SetTimeConfig(ctx context.Context, t Target, c TimeConfig) error
}

// Encoder reads and writes a channel's encoder settings. Channels are 1-based.
type Encoder interface {
	Encoding(ctx context.Context, t Target, channel int) (EncodeConfig, error)
	SetEncoding(ctx context.Context, t Target, channel int, c EncodeConfig) error
}

// PasswordChanger changes the password of the account in t.Creds. The
// device must accept the new password before the caller stores it.
type PasswordChanger interface {
	ChangePassword(ctx context.Context, t Target, newPassword string) error
}

// Rebooter restarts the device.
type Rebooter interface {
	Reboot(ctx context.Context, t Target) error
}
