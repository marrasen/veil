package main

import (
	"image/color"
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/theme"
	"github.com/marrasen/gunim/widget/dock"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/mullvad"
	"github.com/marrasen/veil/settings"
)

// The values the window half and the application half share.

// Phase is how a piece of work stands.
type Phase int

const (
	PhaseIdle Phase = iota
	PhaseWorking
	PhaseDone
	PhaseFailed
)

// The setup wizard's steps.
const (
	stepWelcome = iota
	stepMullvad
	stepFolder
	stepConnect
)

type (
	// SetupState is what the setup wizard shows.
	SetupState struct {
		Step int
		// UseFile says the user sets Veil up with a WireGuard file rather
		// than their account number.
		UseFile bool

		// Logging in: how it goes, and what it says.
		Login      Phase
		LoginSays  string
		DeviceName string
		LoggedIn   bool
		// FullDevices lists the account's devices when it has no room
		// for another, for the user to remove one.
		FullDevices []DeviceRow

		// The file: the server it names, or what is wrong with it.
		ConfigName    string
		ConfigProblem string
		HaveConfig    bool

		Downloads string
		// HasLock says a PIN or password is set. Notice is something to
		// know on the account step, as after restoring a backup.
		HasLock bool
		Notice  string
		// Phase and Detail are how connecting goes on the last step.
		Phase  Phase
		Detail string
	}

	// DeviceRow is a device on the account, in the list to remove one.
	DeviceRow struct {
		ID, Name, Created string
	}

	// MainState is what the main window shows.
	MainState struct {
		VPN      Phase
		Exit     string
		Problem  string
		Notice   string
		Location string
		Torrents []engine.Status
		// Speeds are their speeds lately, by hash, while the list of them
		// shows, and Table how the list is sorted and which columns it has.
		Speeds map[string]SpeedState
		Table  settings.Table
		// Folders are where downloads can go, and Folder the one new
		// ones go to.
		Folders []settings.Folder
		Folder  string
		// Proxy is where the browser proxy listens, or "".
		Proxy string
		// KeepTorrentFiles, Staging and WatchClipboard mirror the
		// settings, for the menus.
		KeepTorrentFiles bool
		Staging          string
		WatchClipboard   bool
		// HasLock says a PIN or password is set.
		HasLock bool
		// Net is what the status bar shows.
		Net NetState

		// Tabs are the tabs, and Layout where they stand, which a window
		// shows again as Rev changes. As Front changes, FrontTab comes to
		// the front.
		Tabs       []Tab
		Layout     dock.Layout
		Rev, Front int
		FrontTab   string
	}

	// NetState is how the browser proxy and the torrent network stand,
	// for the status bar.
	NetState struct {
		// Proxy is where the SOCKS5 proxy listens, or "" if it couldn't
		// start on ProxyPort.
		Proxy     string
		ProxyPort int
		// ProxyOpen is the connections open through it, and ProxyDown and
		// ProxyUp their bytes a second, in and out.
		ProxyOpen          int
		ProxyDown, ProxyUp float64
		// ProxyTotal is the bytes both ways since Veil started, and
		// ProxyServed and ProxyFailed the requests that connected and
		// those that didn't.
		ProxyTotal               int64
		ProxyServed, ProxyFailed int64

		// Torrents says the torrent engine runs.
		Torrents bool
		// DHTNodes is the nodes the DHT knows; Peers the peers connected
		// over every download, and Connecting the connections tried.
		DHTNodes, Peers, Connecting int
		// Down and Up are torrent data a second; DownTotal and UpTotal
		// since the VPN connected.
		Down, Up           float64
		DownTotal, UpTotal int64
	}

	// RemoveState is what the remove dialog asks about.
	RemoveState struct {
		Hash, Name string
	}

	// ServersState is what the location picker shows.
	ServersState struct {
		Choices []ServerRow
		Current string
		Loading bool
		Problem string
	}

	// ServerRow is one line of the picker.
	ServerRow struct {
		Location string
		Title    string
		Detail   string
		City     bool
	}
)

// Intents.
type (
	GoStep         struct{ Step int }
	ConfigText     struct{ Text string }
	ChooseConfig   struct{}
	ConfigDropped  struct{ Paths []string }
	OpenMullvad    struct{}
	UseFile        struct{ On bool }
	LogIn          struct{ Account string }
	RemoveDevice   struct{ ID string }
	ChooseFolder   struct{}
	StartConnect   struct{}
	FinishSetup    struct{}
	AddMagnet      struct{ URI string }
	ChooseTorrents struct{}
	FilesDropped   struct{ Paths []string }
	AskRemove      struct{ Hash, Name string }
	ConfirmRemove  struct {
		Hash string
		// Files deletes what it downloaded as well.
		Files bool
	}
	CancelRemove   struct{}
	SwitchVPN      struct{ On bool }
	RevealTorrent  struct{ Path, Dir string }
	SetUpAgain     struct{}
	PickFolder     struct{ Path string }
	AddFolder      struct{}
	ForgetFolder   struct{ Path string }
	OpenServers    struct{}
	FilterServers  struct{ Text string }
	PickLocation   struct{ Location string }
	QuitVeil       struct{}
	CloseWindow    struct{}
	KeepTorrents   struct{ On bool }
	WatchClipboard struct{ On bool }
	ChooseStaging  struct{}
	ClearStaging   struct{}
	OpenURL        struct{ URL string }
	RegisterLinks  struct{}
)

func init() {
	gunim.RegisterType[SetupState]("veil.setup")
	gunim.RegisterType[MainState]("veil.main")
	gunim.RegisterType[RemoveState]("veil.remove")
	gunim.RegisterType[ServersState]("veil.servers")
	gunim.RegisterType[GoStep]("veil.gostep")
	gunim.RegisterType[ConfigText]("veil.configtext")
	gunim.RegisterType[ChooseConfig]("veil.chooseconfig")
	gunim.RegisterType[ConfigDropped]("veil.configdropped")
	gunim.RegisterType[OpenMullvad]("veil.openmullvad")
	gunim.RegisterType[UseFile]("veil.usefile")
	gunim.RegisterType[LogIn]("veil.login")
	gunim.RegisterType[RemoveDevice]("veil.removedevice")
	gunim.RegisterType[ChooseFolder]("veil.choosefolder")
	gunim.RegisterType[StartConnect]("veil.startconnect")
	gunim.RegisterType[FinishSetup]("veil.finishsetup")
	gunim.RegisterType[AddMagnet]("veil.addmagnet")
	gunim.RegisterType[ChooseTorrents]("veil.choosetorrents")
	gunim.RegisterType[FilesDropped]("veil.filesdropped")
	gunim.RegisterType[AskRemove]("veil.askremove")
	gunim.RegisterType[ConfirmRemove]("veil.confirmremove")
	gunim.RegisterType[CancelRemove]("veil.cancelremove")
	gunim.RegisterType[SwitchVPN]("veil.switchvpn")
	gunim.RegisterType[RevealTorrent]("veil.reveal")
	gunim.RegisterType[SetUpAgain]("veil.setupagain")
	gunim.RegisterType[PickFolder]("veil.pickfolder")
	gunim.RegisterType[AddFolder]("veil.addfolder")
	gunim.RegisterType[ForgetFolder]("veil.forgetfolder")
	gunim.RegisterType[OpenServers]("veil.openservers")
	gunim.RegisterType[FilterServers]("veil.filterservers")
	gunim.RegisterType[PickLocation]("veil.picklocation")
	gunim.RegisterType[QuitVeil]("veil.quit")
	gunim.RegisterType[CloseWindow]("veil.closewindow")
	gunim.RegisterType[KeepTorrents]("veil.keeptorrents")
	gunim.RegisterType[WatchClipboard]("veil.watchclipboard")
	gunim.RegisterType[ChooseStaging]("veil.choosestaging")
	gunim.RegisterType[ClearStaging]("veil.clearstaging")
	gunim.RegisterType[OpenURL]("veil.openurl")
	gunim.RegisterType[RegisterLinks]("veil.registerlinks")
	gunim.RegisterType[LinksState]("veil.links")
}

// serverRows turns the server list into the picker's lines, those that
// match filter. A city that matches brings its country along.
func serverRows(rs mullvad.Relays, filter string, withFile bool) []ServerRow {
	var rows []ServerRow
	if withFile && filter == "" {
		rows = append(rows, ServerRow{Location: "", Title: "The server in my WireGuard file", Detail: "as set up"})
	}
	f := strings.ToLower(filter)
	var pending *ServerRow
	for _, c := range rs.Choices() {
		row := ServerRow{Location: string(c.Location), City: c.City != ""}
		if c.City == "" {
			row.Title = c.Country
		} else {
			row.Title = c.City
		}
		row.Detail = plural(c.Servers, "server", "servers")
		if !row.City {
			r := row
			pending = &r
			if f == "" || strings.Contains(strings.ToLower(c.Country), f) {
				rows = append(rows, row)
				pending = nil
			}
			continue
		}
		if f == "" || strings.Contains(strings.ToLower(c.Country), f) || strings.Contains(strings.ToLower(c.City), f) {
			if pending != nil {
				rows = append(rows, *pending)
				pending = nil
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// Veil's own theme tokens.
var (
	transparentInk = theme.Foreground("veil.none", color.NRGBA{})
	faintInk       = theme.Foreground("veil.faint", color.NRGBA{R: 0x8b, G: 0x91, B: 0x9b, A: 0xff})
	goodInk        = theme.Foreground("veil.good", color.NRGBA{R: 0x2f, G: 0xb3, B: 0x6b, A: 0xff})
	badInk         = theme.Foreground("veil.bad", color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff})
	warnInk        = theme.Foreground("veil.warn", color.NRGBA{R: 0xe0, G: 0xa1, B: 0x2b, A: 0xff})
	smallText      = theme.FontSize("veil.small", 12)
	titleText      = theme.FontSize("veil.title", 26)
)
