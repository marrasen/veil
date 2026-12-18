package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/driver"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"

	"github.com/marrasen/veil/engine"
	"github.com/marrasen/veil/settings"
)

// Offers: every download starts with a dialog that says what it is and
// asks where it goes. A .torrent file opened or handed over, a magnet
// link pasted, or one found on the clipboard, each waits in a queue and
// its dialog shows when the one before is answered.

// offer is a download waiting for the user's answer.
type offer struct {
	id int
	// link is the magnet link, or Veil's copy of the .torrent file, and
	// original the file it came from, deleted once added unless the user
	// keeps them.
	link, original string
	hash           string
	name, detail   string
}

func (o offer) magnet() bool { return o.original == "" }

// AddState is what the add dialog shows.
type AddState struct {
	ID     int
	Name   string
	Detail string
	// Folders are where it can go, and Folder the one chosen.
	Folders []settings.Folder
	Folder  string
	// Staging is the folder it downloads in first, or "".
	Staging string
	// Waits says the VPN is off: the download starts once it connects.
	Waits bool
}

// Intents of the add dialog.
type (
	StartOffer struct {
		ID     int
		Folder string
	}
	CancelOffer struct{ ID int }
	OfferFolder struct{ ID int }
	// ClipboardMagnet is a magnet link found on the clipboard as the
	// window came to the front.
	ClipboardMagnet struct{ URI string }
)

func registerAdd(w *gunim.Window) {
	gunim.RegisterView(w, "add", buildAdd, showAdd)
}

func init() {
	gunim.RegisterType[AddState]("veil.add")
	gunim.RegisterType[StartOffer]("veil.startoffer")
	gunim.RegisterType[CancelOffer]("veil.canceloffer")
	gunim.RegisterType[OfferFolder]("veil.offerfolder")
	gunim.RegisterType[ClipboardMagnet]("veil.clipmagnet")
}

// offerMagnet queues a magnet link.
func (a *app) offerMagnet(uri string) {
	uri = strings.TrimSpace(uri)
	m, err := metainfo.ParseMagnetUri(uri)
	if err != nil {
		a.notice = "That isn't a magnet link Veil can read: " + err.Error()
		return
	}
	o := offer{link: uri, hash: m.InfoHash.HexString(), name: m.DisplayName,
		detail: "Its files and size come from other peers once it starts."}
	if o.name == "" {
		o.name = "Download " + o.hash[:8]
	}
	a.queueOffer(o)
}

// offerFile queues a .torrent file. Veil reads it into a copy of its own
// at once: a browser deletes its copy when it closes.
func (a *app) offerFile(path string) {
	if strings.EqualFold(filepath.Ext(path), shareExt) {
		a.importSites(path)
		return
	}
	if !strings.EqualFold(filepath.Ext(path), ".torrent") {
		a.notice = filepath.Base(path) + " isn't a .torrent file."
		return
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) > 16<<20 {
		a.notice = "Couldn't read " + filepath.Base(path)
		return
	}
	dir := filepath.Join(a.stateDir, "incoming")
	_ = os.MkdirAll(dir, 0o700)
	var id [8]byte
	_, _ = rand.Read(id[:])
	copyPath := filepath.Join(dir, hex.EncodeToString(id[:])+".torrent")
	if err := os.WriteFile(copyPath, b, 0o600); err != nil {
		a.notice = err.Error()
		return
	}
	mi, err := metainfo.LoadFromFile(copyPath)
	var info metainfo.Info
	if err == nil {
		info, err = mi.UnmarshalInfo()
	}
	if err != nil {
		_ = os.Remove(copyPath)
		a.notice = filepath.Base(path) + " isn't a torrent Veil can read."
		return
	}
	files := len(info.UpvertedFiles())
	a.queueOffer(offer{link: copyPath, original: path, hash: mi.HashInfoBytes().HexString(), name: info.BestName(),
		detail: plural(files, "file", "files") + " · " + size(info.TotalLength())})
}

// queueOffer queues o, unless that download is listed or asked about
// already.
func (a *app) queueOffer(o offer) {
	drop := func(why string) {
		a.notice = why
		if !o.magnet() {
			_ = os.Remove(o.link)
		}
	}
	if slices.ContainsFunc(a.shown, func(s engine.Status) bool { return s.Hash == o.hash }) {
		drop("“" + o.name + "” is in the list already.")
		return
	}
	if slices.ContainsFunc(a.offers, func(q offer) bool { return q.hash == o.hash }) ||
		slices.ContainsFunc(a.pending, func(p pendingLink) bool { return p.hash == o.hash }) {
		drop("")
		return
	}
	a.offerSeq++
	o.id = a.offerSeq
	a.offers = append(a.offers, o)
	a.notice = ""
	a.showOffer()
}

// showOffer opens the dialog for the first offer, unless one is open.
func (a *app) showOffer() {
	if a.locked || a.offerShown != 0 || len(a.offers) == 0 {
		return
	}
	if !a.hasWindow() {
		a.show()
		if !a.hasWindow() {
			return
		}
	}
	o := a.offers[0]
	a.offerShown = o.id
	_ = a.c.Mount(gunim.Root, offerID(o.id), "add", a.addState(o))
	_ = a.c.Focus(offerID(o.id))
}

// updateOffer shows the open dialog again, as when the VPN connects.
func (a *app) updateOffer() {
	if a.offerShown != 0 && a.hasWindow() && len(a.offers) > 0 && a.offers[0].id == a.offerShown {
		_ = a.c.Update(offerID(a.offerShown), a.addState(a.offers[0]))
	}
}

func offerID(id int) gunim.ID { return gunim.ID(fmt.Sprintf("add-%d", id)) }

func (a *app) addState(o offer) AddState {
	return AddState{ID: o.id, Name: o.name, Detail: o.detail, Folders: slices.Clone(a.s.Folders), Folder: a.s.Folder,
		Staging: a.s.Staging, Waits: a.eng == nil}
}

// takeOffer takes the offer id off the queue.
func (a *app) takeOffer(id int) (offer, bool) {
	if a.offerShown == id {
		a.offerShown = 0
	}
	i := slices.IndexFunc(a.offers, func(o offer) bool { return o.id == id })
	if i < 0 {
		return offer{}, false
	}
	o := a.offers[i]
	a.offers = slices.Delete(a.offers, i, i+1)
	return o, true
}

func (a *app) startOffer(id int, folder string) {
	o, ok := a.takeOffer(id)
	if ok {
		if a.s.FolderIndex(folder) >= 0 {
			a.s.Folder = folder
			a.save()
		}
		a.pending = append(a.pending, pendingLink{link: o.link, original: o.original, hash: o.hash, dir: a.s.Folder})
		a.addPending()
	}
	a.showOffer()
}

func (a *app) cancelOffer(id int) {
	if o, ok := a.takeOffer(id); ok && !o.magnet() {
		_ = os.Remove(o.link)
	}
	a.showOffer()
}

// offerFolder adds a folder to the list while the dialog asks, and
// chooses it there.
func (a *app) offerFolder(id int) {
	a.choose(driver.ChooseOptions{Title: "Add a download folder", Folders: true},
		func(a *app, paths []string) {
			a.s.AddFolder(paths[0])
			a.save()
			if a.offerShown == id {
				a.updateOffer()
			}
		})
}

// The dialog.

// addParts are the add dialog's parts that change, by dialog. Only the
// UI goroutine touches it.
var addParts = map[*widget.Dialog]*addView{}

type addView struct {
	radio   *widget.RadioGroup
	paths   []string
	staging *widget.Label
	waits   *widget.Label
}

func buildAdd(s AddState) *widget.Dialog {
	d := widget.NewDialog("Download “" + s.Name + "”?")
	d.Icon = icon.Download
	v := &addView{}
	detail := widget.NewLabel(s.Detail)
	detail.Color, detail.LineHeight = faintInk, 20
	to := widget.NewLabel("Save to")
	to.Size, to.Color = smallText, faintInk
	v.radio = widget.NewRadioGroup()
	v.staging = widget.NewLabel("")
	v.staging.Size, v.staging.Color, v.staging.LineHeight = smallText, faintInk, 18
	v.waits = widget.NewLabel("")
	v.waits.Size, v.waits.Color, v.waits.LineHeight = smallText, warnInk, 18
	body := widget.Column(detail, to, v.radio, v.staging, v.waits)
	body.Cross = widget.CrossStretch
	d.Body = &addBody{Flex: body, radio: v.radio}
	d.SetButtons("Download", "Cancel")
	d.AddAction("Add a folder…", widget.Sends(OfferFolder{ID: s.ID}))
	d.OnAccept = func(*gunim.UI) gunim.Intent {
		delete(addParts, d)
		folder := ""
		if i := v.radio.Selected(); i >= 0 && i < len(v.paths) {
			folder = v.paths[i]
		}
		return StartOffer{ID: s.ID, Folder: folder}
	}
	d.OnDismiss = func(*gunim.UI) gunim.Intent {
		delete(addParts, d)
		return CancelOffer{ID: s.ID}
	}
	addParts[d] = v
	showAdd(d, s, nil)
	return d
}

// addBody is the add dialog's words and folders. It tells the dialog of the
// folders, so it opens with the keyboard there and Tab reaches them.
type addBody struct {
	*widget.Flex
	radio *widget.RadioGroup
}

func (b *addBody) Focusables() []gunim.Node { return []gunim.Node{b.radio} }

func showAdd(d *widget.Dialog, s AddState, u *gunim.UI) {
	v := addParts[d]
	if v == nil {
		return
	}
	v.paths = v.paths[:0]
	var items []widget.RadioItem
	chosen := 0
	for i, f := range s.Folders {
		v.paths = append(v.paths, f.Path)
		items = append(items, widget.RadioItem{Label: f.Name, Detail: f.Path, Icon: icon.Folder})
		if f.Path == s.Folder {
			chosen = i
		}
	}
	v.radio.SetItems(items, u)
	v.radio.SetSelected(chosen, u)
	v.staging.Text = ""
	if s.Staging != "" {
		v.staging.Text = "It downloads in " + s.Staging + " first, and moves here once complete."
	}
	v.waits.Text = ""
	if s.Waits {
		v.waits.Text = "The VPN is off. The download starts once it connects."
	}
	if u != nil {
		u.Invalidate()
	}
}
