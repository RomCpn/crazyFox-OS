package osutil

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
)

// Progression de rsync (utilitaire torrent, sauvegarde).

var progressRe = regexp.MustCompile(`^\s*([0-9,]+)\s+([0-9]+)%\s+(\S+)\s+([0-9]+:[0-9]{2}:[0-9]{2})`)

// ParseRsyncProgress lit une ligne --info=progress2 (LC_ALL=C) : octets envoyés, débit, temps restant.
func ParseRsyncProgress(l string) (bytes int64, speed, eta string, ok bool) {
	mm := progressRe.FindStringSubmatch(l)
	if mm == nil {
		return 0, "", "", false
	}
	bytes, _ = strconv.ParseInt(strings.ReplaceAll(mm[1], ",", ""), 10, 64)
	return bytes, mm[3], mm[4], true
}

// ScanLinesCR coupe sur \n et sur \r (rsync réécrit sa ligne de progression avec \r) : bufio.SplitFunc.
func ScanLinesCR(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}
