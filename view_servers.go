package main

import (
	"strings"

	"github.com/marrasen/gunim"
	"github.com/marrasen/gunim/icon"
	"github.com/marrasen/gunim/widget"
)

// serversView picks where Veil's traffic comes out: a country, or a city
// in one. Veil picks a server there, and another on each connection.
type serversView struct {
	*widget.Flex
	search  *widget.TextField
	list    *widget.List
	loading *widget.Fold
	says    *widget.Label
}

func registerServers(w *gunim.Window) {
	registerScreen(w, "servers", depthPage, buildServers, (*serversView).show)
}

func buildServers(ServersState) *serversView {
	v := &serversView{}
	back := widget.NewIconButton(icon.ArrowLeft, "Back")
	back.OnClick = widget.Sends(CloseServers{})
	title := widget.NewLabel("Location")
	title.Size = titleText
	head := widget.Row(back, title)
	head.Cross = widget.CrossCenter

	about := widget.NewLabel("Where your downloads and browsing seem to come from. Veil picks a Mullvad server there, and a fresh one each time it connects.")
	about.Color, about.LineHeight = faintInk, 20

	v.search = widget.NewTextField()
	v.search.Placeholder = "Search countries and cities"
	v.search.Icon = icon.Search
	v.search.Clearable = true
	v.search.OnChange = func(text string, _ *gunim.UI) gunim.Intent { return FilterServers{Text: text} }

	wait := widget.NewLabel("Fetching Mullvad's server list…")
	wait.Color = faintInk
	v.loading = widget.NewFold(widget.NewPad(wait), false)
	v.says = widget.NewLabel("")
	v.says.Color, v.says.Fades = badInk, true

	v.list = widget.NewList()
	v.list.OnActivate = func(k widget.Key, _ *gunim.UI) gunim.Intent {
		return PickLocation{Location: strings.TrimPrefix(string(k), "@")}
	}
	listCol := widget.Column(v.loading, v.list)
	listCol.Cross = widget.CrossStretch
	scroll := widget.NewScroll(listCol)

	col := widget.Column(head, about, v.search, v.says, scroll).Grow(scroll, 1)
	col.Cross = widget.CrossStretch
	v.Flex = widget.Column(widget.NewPad(widget.NewSized(col, 620, 0)))
	v.Flex.Cross = widget.CrossCenter
	v.Flex.Grow(v.Flex.Children()[0], 1)
	return v
}

func (v *serversView) show(s ServersState, u *gunim.UI) {
	v.loading.SetOpen(s.Loading, u)
	v.says.Text = s.Problem
	type row struct {
		ServerRow
		cur bool
	}
	rows := make([]row, len(s.Choices))
	for i, c := range s.Choices {
		rows[i] = row{c, c.Location == s.Current}
	}
	widget.Sync(v.list, u, rows,
		func(r row) widget.Key { return widget.Key("@" + r.Location) },
		func(r row) *serverLine {
			l := newServerLine()
			l.set(r.ServerRow, r.cur)
			return l
		},
		func(l *serverLine, r row, u *gunim.UI) { l.set(r.ServerRow, r.cur) })
	u.Invalidate()
}

// serverLine is a country, or a city under one.
type serverLine struct {
	*widget.Flex
	mark   *widget.Icon
	indent *widget.Sized
	title  *widget.Label
	detail *widget.Label
}

func newServerLine() *serverLine {
	l := &serverLine{
		mark:   widget.NewIcon(icon.Check, ""),
		indent: widget.NewSized(widget.NewSpacer(), 0, 1),
		title:  widget.NewLabel(""),
		detail: widget.NewLabel(""),
	}
	l.detail.Size, l.detail.Color = smallText, faintInk
	spacer := widget.NewSpacer()
	l.Flex = widget.Row(l.indent, l.title, spacer, l.detail, l.mark).Grow(spacer, 1)
	l.Flex.Cross = widget.CrossCenter
	return l
}

func (l *serverLine) set(r ServerRow, cur bool) {
	l.title.Text, l.detail.Text = r.Title, r.Detail
	l.title.Color = widget.Ink
	if r.City {
		l.indent.Width = 22
		l.title.Color = faintInk
	} else {
		l.indent.Width = 0
	}
	if cur {
		l.mark.Color = goodInk
		l.title.Color = goodInk
	} else {
		l.mark.Color = transparentInk
	}
}
