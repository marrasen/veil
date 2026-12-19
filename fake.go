package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/marrasen/veil/fakevpn"
	"github.com/marrasen/veil/search"
	"github.com/marrasen/veil/settings"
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
	file, err := fakeSites(srv, sample, work)
	if err != nil {
		sample.Close()
		srv.Close()
		return nil, err
	}
	log.Printf("fake VPN: file of made-up search sites: %s", file)
	return &fakeVPN{srv: srv, sample: sample}, nil
}

// fakeSites puts two made-up search sites on the fake internet, one that
// answers and one that is gone, and writes a file to import them from. The
// titles are made up, and only the sample can be downloaded.
func fakeSites(srv *fakevpn.Server, sample *fakevpn.Sample, dir string) (string, error) {
	search.AllowHTTP = true
	type row struct {
		Title string `json:"title"`
		Hash  string `json:"hash"`
		Size  int64  `json:"size"`
		Seeds int    `json:"seeds"`
	}
	rows := []row{{"Veil sample download", sample.Hash, 46<<20 + 300<<10, 1}}
	add := func(name string, gb float64, seeds int) {
		rows = append(rows, row{name, fmt.Sprintf("%040x", len(rows)), int64(gb * 1e9), seeds})
	}
	add("Veil of Harbor 2024 1080p AMZN WEB-DL DDP5.1 H.264-GRP", 6.2, 581)
	add("Veil of Harbor 2024 2160p WEB-DL DV HDR DDP5.1 Atmos H.265-GRP", 18.4, 238)
	add("Veil of Harbor 2024 1080p BluRay x265 10bit DDP5.1-GRP", 3.1, 190)
	add("Veil of Harbor 2024 720p WEBRip x264-GRP", 1.4, 44)
	add("Veil of Harbor 2024 HDCAM x264-GRP", 1.2, 900)
	add("The Veil S01 1080p NF WEB-DL DDP5.1 H.264-GRP", 21, 320)
	for e := 1; e <= 8; e++ {
		add(fmt.Sprintf("The Veil S01E%02d 1080p WEB H264-GRP", e), 2.4, 500-e*31)
	}
	add("Veil the novel epub", 0.002, 12)
	add("The Veils - Harbour Lights (2024) [FLAC]", 0.38, 64)
	add("The Veils - Harbour Lights (2024) [24Bit-96kHz] FLAC", 1.1, 41)
	add("The Veils - Harbour Lights (2024) Mp3 320kbps", 0.11, 230)
	add("The Veils - Harbour Lights (Deluxe Edition) 2024 [Vinyl] [FLAC]", 0.5, 12)
	add("The_Veils-Night_Ferry-WEB-FLAC-2021-GRP", 0.31, 2)
	add("The Veils - Night Ferry (2021) [MP3 320]", 0.1, 35)
	add("The Veils - Last Boat Home - Single (2025) [FLAC]", 0.03, 19)
	add("The Veils - Discography (2009-2025) [FLAC]", 6.4, 27)
	add("The Veils Live in Oslo 2023 1080p WEB-DL x264", 4.8, 33)
	srv.Handle("/search", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		words := strings.Fields(strings.ToLower(r.URL.Query().Get("q")))
		found := []row{}
		for _, x := range rows {
			all := true
			for _, word := range words {
				all = all && strings.Contains(strings.ToLower(x.Title), word)
			}
			if all {
				found = append(found, x)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"rows": found})
	}))
	at := "http://" + fakevpn.ServerIP.String()
	fields := search.Fields{Name: "title", Hash: "hash", Size: "size", Seeders: "seeds"}
	b, err := settings.Share([]search.Source{
		{Name: "Made-up site", URL: at + "/search?q={query}", Results: "rows", Fields: fields},
		{Name: "Gone site", URL: at + "/gone?q={query}", Results: "rows", Fields: fields},
	}, "")
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "Made-up sites"+shareExt)
	return file, settings.WriteFile(file, b)
}

func (f *fakeVPN) close() {
	f.sample.Close()
	f.srv.Close()
}
