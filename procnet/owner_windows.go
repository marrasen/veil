// Package procnet finds which program is at the other end of a loopback
// connection, so Veil can say which browser uses its proxy.
package procnet

import (
	"errors"
	"net"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iphlpapi            = windows.NewLazySystemDLL("iphlpapi.dll")
	getExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")
)

const (
	afInet               = 2
	tcpTableOwnerPidAll  = 5
	errInsufficientBuffr = 122
)

// mibTCPRowOwnerPID is MIB_TCPROW_OWNER_PID. Ports are in network byte
// order in the low 16 bits.
type mibTCPRowOwnerPID struct {
	State, LocalAddr, LocalPort, RemoteAddr, RemotePort, OwningPid uint32
}

// Owner returns the file name of the program that opened the connection
// whose server side is c, as "mullvadbrowser.exe". c is a connection a
// listener on this computer accepted.
func Owner(c net.Conn) (string, error) {
	client, ok1 := c.RemoteAddr().(*net.TCPAddr)
	server, ok2 := c.LocalAddr().(*net.TCPAddr)
	if !ok1 || !ok2 {
		return "", errors.New("not a TCP connection")
	}
	pid, err := pidOf(client.Port, server.Port)
	if err != nil {
		return "", err
	}
	return exeName(pid)
}

// pidOf finds the process whose socket runs from local port lport to
// remote port rport: the client's end of the connection.
func pidOf(lport, rport int) (uint32, error) {
	var size uint32
	for range 4 {
		var buf []byte
		var p uintptr
		if size > 0 {
			buf = make([]byte, size)
			p = uintptr(unsafe.Pointer(&buf[0]))
		}
		r, _, _ := getExtendedTcpTable.Call(p, uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPidAll, 0)
		if r == errInsufficientBuffr {
			size += 4096 // the table may grow before the next call
			continue
		}
		if r != 0 {
			return 0, windows.Errno(r)
		}
		if len(buf) < 4 {
			continue
		}
		n := *(*uint32)(unsafe.Pointer(&buf[0]))
		rows := unsafe.Slice((*mibTCPRowOwnerPID)(unsafe.Pointer(&buf[4])), n)
		for _, row := range rows {
			if port(row.LocalPort) == lport && port(row.RemotePort) == rport {
				return row.OwningPid, nil
			}
		}
		return 0, errors.New("no such connection")
	}
	return 0, errors.New("the connection table kept growing")
}

func port(v uint32) int { return int(v&0xff)<<8 | int(v>>8&0xff) }

var (
	namesMu sync.Mutex
	names   = map[uint32]string{}
)

func exeName(pid uint32) (string, error) {
	namesMu.Lock()
	name, ok := names[pid]
	namesMu.Unlock()
	if ok {
		return name, nil
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", err
	}
	name = filepath.Base(windows.UTF16ToString(buf[:size]))
	namesMu.Lock()
	names[pid] = name
	namesMu.Unlock()
	return name, nil
}
