// Package vendorinfo provides offline longest-prefix MAC vendor lookup.
package vendorinfo

import (
	"bufio"
	_ "embed"
	"net"
	"strconv"
	"strings"
)

//go:embed manuf
var database string
var prefixes = load(database)

func load(data string) map[int]map[uint64]string {
	out := map[int]map[uint64]string{}
	scanner := bufio.NewScanner(strings.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 {
			continue
		}
		addr, mask, hasMask := strings.Cut(strings.TrimSpace(fields[0]), "/")
		bits := 24
		if hasMask {
			n, err := strconv.Atoi(mask)
			if err != nil {
				continue
			}
			bits = n
		}
		hex := strings.ReplaceAll(addr, ":", "")
		if len(hex) > 12 || bits < 1 || bits > 48 {
			continue
		}
		hex += strings.Repeat("0", 12-len(hex))
		value, err := strconv.ParseUint(hex, 16, 64)
		if err != nil {
			continue
		}
		if out[bits] == nil {
			out[bits] = map[uint64]string{}
		}
		out[bits][value>>uint(48-bits)] = strings.TrimSpace(fields[2])
	}
	if out[24] == nil {
		out[24] = map[uint64]string{}
	}
	out[24][0x525400] = "QEMU/KVM virtual machine"
	return out
}
func Lookup(address string) string {
	mac, err := net.ParseMAC(address)
	if err != nil || len(mac) != 6 {
		return ""
	}
	var value uint64
	for _, b := range mac {
		value = value<<8 | uint64(b)
	}
	for bits := 48; bits > 0; bits-- {
		if vendor := prefixes[bits][value>>uint(48-bits)]; vendor != "" {
			return vendor
		}
	}
	return ""
}
