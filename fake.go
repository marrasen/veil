package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/marrasen/veil/fakevpn"
)

// fakeVPNFlag, set by -fakevpn, connects to a fake VPN inside the
// process in place of Mullvad, for trying Veil out and testing it. It
// never reaches the real internet: behind the fake server there is only
// a seeder sharing a sample download.
var fakeVPNFlag bool

// fakeAddFlag, set by -fakeadd, adds the sample download without asking,
// for screenshots.
var fakeAddFlag bool

// fakeRate is how fast the fake internet sends, so a download takes long
// enough to watch.
const fakeRate = 4 << 20

type fakeVPN struct {
	srv    *fakevpn.Server
	sample *fakevpn.Sample
}

// startFakeVPN starts the fake server and its sample download. The
// sample is the same every run, so its magnet link is too.
func startFakeVPN(stateDir string) (*fakeVPN, error) {
	srv, err := fakevpn.Start(fakevpn.Options{Rate: fakeRate})
	if err != nil {
		return nil, err
	}
	work := filepath.Join(os.TempDir(), "veil-fakevpn")
	_ = os.RemoveAll(work)
	sample, err := srv.Seed(work, "Veil sample download", []fakevpn.SampleFile{
		{Path: "Big file.bin", Size: 40 << 20},
		{Path: "Extras/Notes.bin", Size: 6 << 20},
		{Path: "Extras/Small.bin", Size: 300 << 10},
	}, 7)
	if err != nil {
		srv.Close()
		return nil, err
	}
	log.Printf("fake VPN: sample magnet link: %s", sample.Magnet)
	log.Printf("fake VPN: sample .torrent file: %s", sample.TorrentFile)
	return &fakeVPN{srv: srv, sample: sample}, nil
}

func (f *fakeVPN) close() {
	f.sample.Close()
	f.srv.Close()
}
