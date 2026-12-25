package discovery

import (
	"errors"
	"net"
	"syscall"
	"unsafe"
)

var procGetIpNetTable = syscall.NewLazyDLL("iphlpapi.dll").NewProc("GetIpNetTable")

// mibIPNetRow is MIB_IPNETROW.
type mibIPNetRow struct {
	Index       uint32
	PhysAddrLen uint32
	PhysAddr    [8]byte
	Addr        uint32 // network byte order
	Type        uint32 // 2 invalid, 3 dynamic, 4 static
}

// arpTable reads the IPv4 neighbour table with GetIpNetTable. Read only;
// nothing is sent.
func arpTable() (map[string]string, error) {
	var size uint32
	r, _, _ := procGetIpNetTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if r != 122 && r != 0 { // ERROR_INSUFFICIENT_BUFFER
		return nil, syscall.Errno(r)
	}
	if size == 0 {
		return map[string]string{}, nil
	}
	buf := make([]byte, size)
	r, _, _ = procGetIpNetTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if r != 0 {
		return nil, syscall.Errno(r)
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := unsafe.Sizeof(mibIPNetRow{})
	if uintptr(4)+uintptr(n)*rowSize > uintptr(len(buf)) {
		return nil, errors.New("GetIpNetTable: short buffer")
	}
	out := map[string]string{}
	for i := uintptr(0); i < uintptr(n); i++ {
		row := (*mibIPNetRow)(unsafe.Pointer(&buf[4+i*rowSize]))
		if row.Type == 2 || row.PhysAddrLen != 6 {
			continue
		}
		a := row.Addr
		ip := net.IPv4(byte(a), byte(a>>8), byte(a>>16), byte(a>>24)).String()
		if mac := normMAC(net.HardwareAddr(row.PhysAddr[:6]).String()); mac != "" && mac != "ff:ff:ff:ff:ff:ff" && mac != "00:00:00:00:00:00" {
			out[ip] = mac
		}
	}
	return out, nil
}
