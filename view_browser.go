package main

import (
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/links"
)

// browserView walks through pointing Mullvad Browser at Veil's proxy,
// and ticks each check off as Veil sees it work.
type browserView struct {
	*widget.Flex
	host, port   *widget.Label
	proxyCheck   *checkRow
	vpnCheck     *checkRow
	browserCheck *checkRow
	dnsCheck     *checkRow
	others       *widget.Label
	linksCheck   *checkRow
	linksBtn     *widget.Button
	settingsF    *widget.Fold
}

func registerBrowser(w *gunim.Window) {
	gunim.RegisterType[BrowserState]("veil.browser")
	gunim.RegisterType[OpenBrowserSetup]("veil.openbrowser")
	gunim.RegisterType[CloseBrowserSetup]("veil.closebrowser")
	gunim.RegisterView(w, "browser", buildBrowser, (*browserView).show)
}

type (
	OpenBrowserSetup  struct{}
	CloseBrowserSetup struct{}
)

func buildBrowser(BrowserState) *browserView {
	v := &browserView{}
	shield := widget.NewIcon(icon.ShieldCheck, "")
	name := widget.NewLabel("Veil")
	name.Size = widget.HeadingSize
	where := widget.NewLabel("Browser")
	where.Size, where.Color = smallText, faintInk
	spacer := widget.NewSpacer()
	head := widget.Row(shield, name, spacer, where).Grow(spacer, 1)
	head.Cross = widget.CrossCenter

	title := widget.NewLabel("Browse through Veil")
	title.Size = titleText
	intro := widget.NewLabel("Send Mullvad Browser's traffic through Veil's VPN connection, so websites never see your own address.")
	intro.LineHeight = 21
	get := widget.NewLink("Don't have Mullvad Browser yet? Download it from mullvad.net")
	get.OnClick = widget.Sends(OpenURL{URL: "https://mullvad.net/en/download/browser/windows"})

	v.host = widget.NewLabel("127.0.0.1")
	v.port = widget.NewLabel("1080")
	steps := widget.Column(
		step(1, "In Mullvad Browser, open ≡ → Settings → Privacy and security, and scroll down to Connection and software security."),
		step(2, "Click Configure proxy, and choose Manual proxy configuration."),
		step(3, "Fill in SOCKS Host and Port, and choose SOCKS v5. Leave HTTP Proxy and HTTPS Proxy empty."),
		widget.Row(widget.NewSized(widget.NewSpacer(), 18, 0), copyField("SOCKS Host", v.host), widget.NewSized(widget.NewSpacer(), 16, 0), copyField("Port", v.port)),
		step(4, "Tick Proxy DNS when using SOCKS v5, and press OK."),
		step(5, "Paste this address into Mullvad Browser. It should say you are using Mullvad VPN, and its Check for leaks finds none. Veil ticks the checks below as it sees the traffic."),
		widget.Row(widget.NewSized(widget.NewSpacer(), 18, 0), copyField("Address", widget.NewLabel("https://am.i.mullvad.net"))),
	)
	steps.Cross = widget.CrossStretch
	stepsHead := widget.NewLabel("Set it up")
	stepsHead.Upper, stepsHead.Size, stepsHead.Color = true, smallText, faintInk

	v.proxyCheck = newCheck()
	v.vpnCheck = newCheck()
	v.browserCheck = newCheck()
	v.dnsCheck = newCheck()
	v.others = widget.NewLabel("")
	v.others.Size, v.others.Color, v.others.Fades = smallText, faintInk, true
	checks := widget.Column(v.proxyCheck, v.vpnCheck, v.browserCheck, v.dnsCheck, v.others)
	checks.Cross = widget.CrossStretch
	checksHead := widget.NewLabel("Checks")
	checksHead.Upper, checksHead.Size, checksHead.Color = true, smallText, faintInk

	v.linksCheck = newCheck()
	linksText := widget.NewLabel("Click a magnet link or a .torrent file in Mullvad Browser and it goes straight to Veil. The first time, the browser asks: pick Veil, and tick the box to always do so.")
	linksText.LineHeight, linksText.Color = 20, faintInk
	v.linksBtn = plain("Open torrent links in Veil", icon.Link, RegisterLinks{})
	v.settingsF = hFold(plain("Choose Veil in Windows settings…", icon.ExternalLink, OpenURL{URL: links.SettingsURI}), false)
	linkButtons := widget.Row(v.linksBtn, v.settingsF)
	linkButtons.PartGaps = true
	linksCol := widget.Column(v.linksCheck, linksText, linkButtons)
	linksCol.Cross = widget.CrossStretch
	linksHead := widget.NewLabel("Torrent links")
	linksHead.Upper, linksHead.Size, linksHead.Color = true, smallText, faintInk

	body := widget.Column(title, intro, get, stepsHead, widget.NewCard(steps), checksHead, widget.NewCard(checks), linksHead, widget.NewCard(linksCol))
	body.Cross = widget.CrossStretch
	scroll := widget.NewScroll(widget.NewPad(body))

	back := primary("Done", icon.Check, CloseBrowserSetup{})
	spacer2 := widget.NewSpacer()
	buttons := widget.Row(spacer2, back).Grow(spacer2, 1)

	col := widget.Column(head, widget.NewDivider(), scroll, buttons).Grow(scroll, 1)
	col.Cross = widget.CrossStretch
	v.Flex = widget.Column(widget.NewPad(widget.NewSized(col, 640, 0)))
	v.Flex.Cross = widget.CrossCenter
	v.Flex.Grow(v.Flex.Children()[0], 1)
	return v
}

func step(n int, text string) gunim.Node {
	num := widget.NewLabel(fmt.Sprintf("%d.", n))
	num.Color = faintInk
	num.Features = "tnum"
	l := widget.NewLabel(text)
	l.LineHeight = 20
	r := widget.Row(widget.NewSized(num, 18, 0), l).Grow(l, 1)
	r.Cross = widget.CrossStart
	return r
}

// copyField shows a value to type into the browser, with a button that
// copies it.
func copyField(name string, value *widget.Label) gunim.Node {
	caption := widget.NewLabel(name)
	caption.Size, caption.Color = smallText, faintInk
	value.Features = "tnum"
	value.Selectable = true
	b := widget.NewIconButton(icon.Copy, "Copy "+name)
	b.OnClick = func(u *gunim.UI) gunim.Intent {
		u.SetClipboard(value.Text)
		b.Icon = icon.Check
		u.Invalidate()
		u.After(1500*time.Millisecond, func(u *gunim.UI) {
			b.Icon = icon.Copy
			u.Invalidate()
		})
		return nil
	}
	r := widget.Row(caption, value, b)
	r.Cross = widget.CrossCenter
	return r
}

func (v *browserView) show(s BrowserState, u *gunim.UI) {
	v.showLinks(s.Links, u)
	if host, port, err := net.SplitHostPort(s.Proxy); err == nil {
		v.host.Text, v.port.Text = host, port
		v.proxyCheck.set(checkGood, "Veil's proxy is listening on "+s.Proxy+", for programs on this computer only.", u)
	} else {
		v.proxyCheck.set(checkBad, "Veil's proxy couldn't start. Another program may be using port 1080.", u)
	}
	switch s.VPN {
	case PhaseDone:
		v.vpnCheck.set(checkGood, "The VPN is connected.", u)
	case PhaseWorking:
		v.vpnCheck.set(checkBusy, "The VPN is connecting…", u)
	default:
		v.vpnCheck.set(checkBad, "The VPN is off, so the proxy refuses everything. Turn it on in Veil's main window.", u)
	}

	var mb *BrowserApp
	var others []string
	for i := range s.Apps {
		a := &s.Apps[i]
		if strings.EqualFold(a.Exe, mullvadBrowserExe) {
			mb = a
		} else {
			others = append(others, a.Name)
		}
	}
	switch {
	case mb == nil:
		v.browserCheck.set(checkBusy, "Waiting for Mullvad Browser. Once it's set up, open any website.", u)
		v.dnsCheck.set(checkWait, "Website names will be checked once Mullvad Browser uses the proxy.", u)
	case mb.Failed == mb.Requests:
		v.browserCheck.set(checkBad, "Mullvad Browser reaches Veil, but nothing gets through: is the VPN on?", u)
		v.dnsCheck.set(checkWait, "Website names will be checked once pages load.", u)
	default:
		v.browserCheck.set(checkGood, fmt.Sprintf("Mullvad Browser goes through the VPN. Last seen %s.", ago(s.Now.Sub(mb.Last))), u)
		if mb.NamesProxied {
			v.dnsCheck.set(checkGood, "Website names are looked up through the VPN, so your internet provider can't see which sites you visit.", u)
		} else {
			v.dnsCheck.set(checkBad, "Mullvad Browser looks website names up itself, through your internet provider. Tick Proxy DNS when using SOCKS v5.", u)
		}
	}
	if len(others) > 0 {
		v.others.Text = "Also using the proxy: " + strings.Join(others, ", ") + "."
	} else {
		v.others.Text = ""
	}
	u.Invalidate()
}

func ago(d time.Duration) string {
	switch {
	case d < 5*time.Second:
		return "just now"
	case d < time.Minute:
		return fmt.Sprintf("%d seconds ago", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	}
	return "over an hour ago"
}

// checkRow is one check: an icon that says how it stands, and words.
type checkRow struct {
	*widget.Flex
	icon  *widget.Icon
	text  *widget.Label
	state checkState
}

type checkState int

const (
	checkWait checkState = iota
	checkBusy
	checkGood
	checkBad
)

func newCheck() *checkRow {
	r := &checkRow{icon: widget.NewIcon(icon.CircleDashed, ""), text: widget.NewLabel(""), state: -1}
	r.text.Fades = true
	r.text.LineHeight = 20
	r.Flex = widget.Row(r.icon, r.text).Grow(r.text, 1)
	r.Flex.Cross = widget.CrossStart
	return r
}

func (r *checkRow) set(s checkState, text string, u *gunim.UI) {
	r.text.Text = text
	if s == r.state {
		return
	}
	r.state = s
	r.icon.Spin = false
	switch s {
	case checkWait:
		r.icon.Icon, r.icon.Color = icon.CircleDashed, faintInk
		r.text.Color = faintInk
	case checkBusy:
		r.icon.Icon, r.icon.Color, r.icon.Spin = icon.LoaderCircle, faintInk, true
		r.text.Color = widget.Ink
	case checkGood:
		r.icon.Icon, r.icon.Color = icon.CircleCheck, goodInk
		r.text.Color = widget.Ink
		r.icon.DrawOn(500 * time.Millisecond)
	case checkBad:
		r.icon.Icon, r.icon.Color = icon.TriangleAlert, badInk
		r.text.Color = widget.Ink
	}
}

func (v *browserView) showLinks(l LinksState, u *gunim.UI) {
	switch {
	case l.Problem != "":
		v.linksCheck.set(checkBad, "Couldn't set it up: "+l.Problem, u)
	case l.Magnet && l.Torrent:
		v.linksCheck.set(checkGood, "Windows opens magnet links and .torrent files with Veil.", u)
	case l.Tried:
		what := "magnet links"
		switch {
		case !l.Magnet && !l.Torrent:
			what = "magnet links and .torrent files"
		case l.Magnet:
			what = ".torrent files"
		}
		v.linksCheck.set(checkBad, "Another program is still your choice for "+what+". Pick Veil for them in Windows settings.", u)
	default:
		v.linksCheck.set(checkWait, "Magnet links and .torrent files don't open in Veil yet.", u)
	}
	done := l.Magnet && l.Torrent
	v.linksBtn.Disabled = done
	v.settingsF.SetOpen(l.Tried && !done, u)
}
