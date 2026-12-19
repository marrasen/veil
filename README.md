# Veil

A torrent app for Windows that can reach the internet only through Mullvad VPN.

Veil carries its own WireGuard connection inside the app, in a user-space
network stack. The torrent engine is given no other network, so if the VPN
drops, downloads stop: there is no other route to fall back to. Nothing
changes in Windows' networking (no adapter, no driver, no admin rights), and
the rest of the computer uses the internet as usual.

You need a [Mullvad VPN](https://mullvad.net) account. Veil isn't made by or
affiliated with Mullvad.

## For friends: setting up

1. Download `veil_…_windows_amd64.exe` from the
   [latest release](https://github.com/marrasen/veil/releases/latest) and run it.
   It installs itself for your Windows user only (no admin rights), in
   `%LOCALAPPDATA%\Programs\veil`, with a Start menu shortcut. Windows may warn
   about an unknown publisher the first time, because the program isn't code-signed.
2. Type your Mullvad account number and press **Log in**. Veil adds this
   computer to the account as a device with its own key, like the Mullvad app.
   If the account already has five devices, Veil lists them so you can remove one.
   (Rather not hand over the number? "Use a WireGuard file instead" takes a file
   from mullvad.net → WireGuard configuration.)
3. Pick a download folder, then press Connect.
4. Paste magnet links or drop `.torrent` files.

All settings, the account number and key included, are stored encrypted under
your Windows login (DPAPI), in `%APPDATA%\Veil`. You can add a PIN or password
on top; see *Lock* below.

## Everyday use

- **Tabs**: the downloads, each search, each download's details and the settings pages
  open in tabs, with the menu, the VPN switch and the status bar always in view. The **+**,
  or Ctrl+T, opens a new search, and Ctrl+W closes a tab. Drag a tab to the edge of
  the window to see two side by side, onto another row of tabs to move it there, or out of the window to
  give it a window of its own. Double-click a tab to fill the window with it, and again to go back.
  Closing the main window closes the others too. The tabs aren't saved when Veil quits.
- **The figure in the corner**, and in the tray, shows how the VPN stands: green with the veil
  down when you're protected, amber and half lifted while connecting, red with the
  face showing when the VPN is off.
- **Location**: the pin button beside **Search** opens a list of countries and
  cities, with search. Veil picks a server there, a fresh one each time it
  connects, and reconnects straight away when you change it.
- **Adding a download**: opening a `.torrent` file, pasting a magnet link, or
  having one on the clipboard when Veil's window comes to the front opens a
  dialog. It says what the download is and asks which download folder it goes
  to; **Add a folder…** there adds another on the spot. A clipboard link is
  offered once. Turn that off with *Settings → Offer magnet links on the clipboard*.
  Added while the VPN is off, a download waits and starts once it connects.
- **The table of downloads**: click a column's title to sort by it, and again for the other way
  round. The buttons above the table show only the downloads that are under way, paused, done or stopped, and the
  field beside them filters by name or folder. The button at the far right, or a right-click on
  the titles, picks which columns show. Columns that don't fit scroll sideways: drag the bar under them, or
  turn the wheel with Shift held. Veil remembers the columns and the sorting. The dates and totals are kept in the encrypted list
  of downloads. Downloads added before this table came have no dates.
- **Health**: how well a running download can be had from the peers Veil is connected to. *Great* is
  10 or more peers with all of it, *Good* 3 to 9, and *Fair* 1 or 2, or none but all the parts between them.
  *Poor* means some parts are with nobody connected, so it can't finish yet, and *No peers* that nobody has
  answered; both show after 2 minutes of looking. It goes by real connections, not by the numbers trackers and search sites give.
- **Search**: the **Search** button asks search sites for torrents, all at once and
  through the VPN only. Veil comes with no sites. Add them one by one or import a file of them under
  *Settings → Search sites…*, or drop the file on the list of downloads. Veil shows the addresses before it adds
  them. Results are grouped by film, season or episode. **Best** is the copy most
  people would want: 1080p with enough seeders and a good picture, or 4K with *Recommend 4K
  copies first* on. **Download** opens the same dialog as any other download.
  **Video** and **Music** under the search field pick what to look for.
- **Searching for music**: results are grouped by artist and album, with singles, discographies, and concerts and
  music videos in groups of their own. **Best** is FLAC (which keeps all of the CD's sound) at the CD's own quality when at least 5 people share it, then 24-bit FLAC,
  then MP3 320 and formats as good. Recordings from vinyl come after others of the same format. *Smaller file* offers an MP3 beside it. *Recommend MP3 before FLAC*, under
  *Settings → Search sites…*, turns the order round. Veil goes by the names only, so a copy named badly can end up under *Other results*.
- **Favorite searches**: the star keeps a search under the bookmark button beside it. Locking Veil closes the searches. Veil keeps no other record of what you search for.
- **Notes**: the list button beside **Search**, or *File → Notes*, opens lists of what you want to look for
  later, such as a film that isn't out yet. Make a list for each kind, such as Films or Music, and say whether it searches for video or music. Type a note and press Enter; give it
  search words of its own if the note isn't what to search for. The magnifying glass on a note searches for it in a
  new tab. Tick a note when you're done with it. **Hide ticked** shows only the rest, and a line under the list brings the ticked ones back. The pencil
  changes a note or moves it to another list, the bin deletes it at once, and the **…** button renames or deletes
  the list, or deletes its ticked notes. Notes are encrypted with your other settings, and with your PIN or password if you have set one.
- **Adding a search site by hand**: *Settings → Search sites… → Add a site…* takes a name and
  the address of a search. Press **Try it**: Veil asks the site through the VPN, works out
  where in the answer the torrents are, and shows some it found. It works with sites that answer with
  JSON, which is data for programs (often called an API), not with those that only have web pages.
  *Use it for* keeps a site to films and shows, or to music. Where Veil can't tell, it lists what the answer holds so you can fill in the rest. The pencil changes a site later.
  If the address has a personal key in it, a file you share with friends has it too.
- **Sharing search sites**: *Settings → Search sites… → Share with a friend…* writes your
  sites, and nothing else, to a `.veilsearch` file for a friend's Veil. You can give
  the file a password.
- **Download folders**: the folder button next to **Add** picks the folder the
  dialog suggests. Add more folders from the same menu, such as a USB or network drive.
  Each download stays in the folder it was added to; the folder button on a row shows it.
- **Staging folder**: with *Settings → Staging folder…* set, downloads land there
  while they download and move to their folder once complete. Across drives,
  Veil copies the files and then deletes them from the staging folder.
- **Details**: click a download to open a tab with its speed over the last three minutes and
  its files, each with how much of it is done.
- **Pause and resume**: the pause button on a download, or on its details page.
  A paused download neither downloads nor shares, and stays paused when Veil
  starts again.
- **Lock**: *Settings → Lock with a PIN or password…* encrypts all settings with
  it as well. Veil then asks for it each time it starts, also after an update,
  and until you type it the VPN stays off and downloads wait. *File → Lock Veil*
  (or the tray menu) locks the window at once while downloads go on. Nobody can
  recover a forgotten PIN: *Forgot it?* deletes the settings and the list of
  downloads, and you set Veil up again. The list of downloads, in
  `%APPDATA%\Veil\torrents`, is encrypted too: names, files, magnet links and
  folders. Someone who reads that folder can still see how many downloads there
  are, roughly how long each one's list of files and pieces is, and which piece
  numbers are done. Not encrypted: the downloaded files themselves.
- **Backup**: *Settings → Back up settings…* writes the settings, search sites, favorite
  searches, notes and account number to a file encrypted with a password of its own. The password is all that
  protects the file, so make it long. This computer's VPN key, a WireGuard file and
  the list of downloads aren't in it. *Restore a backup…*, there or on the first
  page of the setup, puts it back. On a new computer Veil logs in to the account
  and gets a key of its own.
- **Menu bar**: *File* opens `.torrent` files, adds a download folder,
  closes the window (Veil keeps downloading) or quits Veil (downloads and the
  VPN stop, and nothing keeps running). *Settings* holds the location, the
  browser proxy and torrent links, whether to delete `.torrent` files once added,
  and the Mullvad account setup.
- **Status bar**: along the bottom, the SOCKS5 proxy's address, open
  connections and speed, and the torrent network's DHT nodes, peers and speed.
  Hover over the figures for totals.
- **Tray**: closing the window keeps Veil running in the tray. Its icon
  shows how the VPN stands. Click it to open the window; its menu turns the VPN on or off or quits Veil.
  Veil tells you when a download finishes. Starting Veil again just
  brings up the running one.
- **Programs in a download**: fake films are a common way to spread malware. When
  a download holds a program, script or shortcut (such as `.exe`), Veil stops it
  before downloading anything and says so. It goes on only if you choose
  *Download it anyway*. Veil goes by the files' names, doesn't look inside them
  or inside archives such as `.zip`, and is no virus scanner.
- **Removing a download** keeps no history. Veil deletes its copy of the
  torrent's metadata, the magnet link, the folder it went to and its record of
  which pieces are done. The downloaded files stay, unless you tick *Also delete
  the downloaded files*: then they go for good, and other files in the same
  folder stay. By default Veil also
  deletes a `.torrent` file you add once it is added, since it keeps its own
  copy while the download is listed; untick *Settings → Delete .torrent files once added*
  to keep them.

- **Updates**: with *Keep Veil up to date* ticked in the installer, Veil looks
  for new releases on GitHub a minute after it starts and every four hours.
  It looks **through the VPN only**, so it finds them while the VPN is on.
  A new release is put in place for the next start, and the tray menu offers
  *Restart to update*. Veil runs an update only if it is signed with the
  project's release key. *Help → Check for updates…* checks now, also through
  the VPN only, and offers a newer release to update and restart into.
  *Help → About Veil…* shows the version and what each release changed.
- **Uninstall**: from Windows Settings → Apps → Installed apps, like any program.
- **Torrent links**: on the *Browse through Veil* page, **Open torrent links in Veil**
  makes Windows hand magnet links and `.torrent` files to Veil. This is for your
  Windows user only; no admin rights needed. If you once chose another torrent app for them,
  Windows keeps that choice. The page then offers a button to Default apps so you can pick Veil.
  Links that arrive while the VPN is off wait, and are added once it connects.

Before the first connection, Veil talks to `api.mullvad.net` directly for
logging in and the server list. After that, refreshing the server list goes through the VPN.

## Browsing through Veil

While Veil runs, it offers a SOCKS5 proxy on `127.0.0.1:1080` that goes
through the same VPN connection. **Settings → Browser proxy and torrent links…**
(or the SOCKS5 address in the status bar) walks through the setup and ticks off live checks: that traffic
from `mullvadbrowser.exe` arrives (Veil asks Windows which program opened each
connection), and that the browser hands website names to the proxy instead of
looking them up through your internet provider. In Mullvad Browser (or Firefox):

1. ≡ → Settings → Privacy and security → Connection and software security → **Configure proxy**.
2. **Manual proxy configuration**: SOCKS Host `127.0.0.1`, Port `1080`, **SOCKS v5**.
   Leave the HTTP and HTTPS proxy fields empty.
3. Tick **Proxy DNS when using SOCKS v5**.
4. Open https://am.i.mullvad.net. It should say you're using Mullvad.

When the VPN is off or Veil is closed, pages don't load at all. They never go
out directly. Only programs on this computer can use the proxy.

## How it stays private

| Way out | What Veil does |
| --- | --- |
| Peer connections (TCP) | Library's own sockets off; a dialer and listener inside the tunnel instead |
| uTP and DHT (UDP) | One UDP socket inside the tunnel |
| Trackers, metadata, web seeds | Dialers and sockets from the tunnel, no proxy |
| DNS, from any code | `tunnel.GuardDNS` replaces the process resolver; with no tunnel, lookups fail |
| Searches | Asked through the tunnel, and only once the exit check has passed; stopped when the VPN goes off. No cookies |
| UPnP / NAT-PMP | Off (they talk to the home router) |
| Local peer discovery | Off (it multicasts on the home network) |
| WebTorrent / WebRTC | Off (own sockets, ICE) |
| Update checks, and any other HTTP from Go's default client | `tunnel.GuardHTTP` makes the default transport dial through the tunnel; with no tunnel, requests fail |
| Mullvad API, before the first connection | Direct to `api.mullvad.net`, only for logging in and the first server list |

The PIN or password becomes a key through Argon2id, and XChaCha20-Poly1305
encrypts the settings with it, inside Windows' own encryption. Someone who
copies the file can't try out PINs without your Windows login too. It doesn't
protect against a program running as you while Veil is unlocked.

## Describing a search site

A site can be used if it answers a search with JSON (a common data format) that has each torrent's name,
infohash and seeders. A `.veilsearch` file without a password looks like this:

```json
{
  "kind": "veil search sites",
  "version": 1,
  "sites": [
    {
      "name": "Example",
      "url": "https://search.example/api?q={query}",
      "results": "data.items",
      "fields": {
        "name": "title",
        "hash": "infohash",
        "magnet": "magnet",
        "size": "bytes",
        "seeders": "seeders",
        "leechers": "leechers"
      }
    }
  ]
}
```

`{query}` is where the search words go. `results` is where the list of
torrents is, with dots between the names; leave it out when the answer is the
list itself. `size` and `leechers` are optional, and so is one of `hash` and `magnet`.
A file with a site that has only `magnet` needs a Veil newer than 0.3.1. The address must
start with `https://`. A file can't hold code, only addresses and names.

## Checking it

`veilcheck` downloads a legal test torrent (Big Buck Bunny) through the tunnel
and then lists every socket the process holds on the real network. Only
WireGuard's own UDP sockets may be there.

```sh
go run ./cmd/veilcheck -config mullvad.conf -for 60s
```

## Testing without Mullvad

`-fakevpn` connects to a fake VPN inside the process instead of Mullvad. It
runs a WireGuard server on the loopback address, and Veil's tunnel connects to
it through the same code as to Mullvad. Behind it is a small fake internet that
never reaches the real one: the exit check, a DNS server that knows no names,
and a seeder sharing a sample download at 4 MB/s. Veil logs the sample's magnet
link; pass it on the command line to see the add dialog. `-fakeadd` adds the
sample straight away, and `-view details` opens its details page. It also
writes a file with two made-up search sites and logs where; pass the file on the
command line to import it.

```sh
go run . -fakevpn -fakeadd
```

The `fakevpn` package's tests download through it, so `go test ./...` covers
the tunnel, the torrent engine, the staging folder, pausing and removal
end to end.

## Building

```sh
CGO_ENABLED=0 go build -ldflags -H=windowsgui -o Veil.exe .
CGO_ENABLED=0 go test ./...
```

A build without a version runs as it is, with no installer and no updates.
`winres/` holds the icon and manifest built into the program
(`rsrc_windows_amd64.syso`); after changing the icon:

```sh
go run ./tools/genicon winres/icon.png
go run github.com/tc-hib/go-winres@v0.3.3 make --arch amd64
```

### Releasing

Push a tag such as `v0.2.0`. The release workflow tests, builds
`veil_0.2.0_windows_amd64.exe`, writes `SHA256SUMS`, signs it with the
`GUNIM_SIGN_KEY` secret ([gunimsign](https://github.com/marrasen/gunim/tree/main/tools/gunimsign)),
and publishes the release. Installed copies take it as their next update.

## Known limits

- Mullvad forwards no ports, so others can't connect in; downloads work, seeding is limited.
- Windows Firewall may ask once about network access for WireGuard's UDP socket. Either answer works.
- IPv4 only inside the tunnel.

## License

MIT, see [LICENSE](LICENSE). Veil uses
[anacrolix/torrent](https://github.com/anacrolix/torrent) (MPL-2.0),
[wireguard-go](https://git.zx2c4.com/wireguard-go) (MIT) and
[gunim](https://github.com/marrasen/gunim) (Apache-2.0).
