// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build !js

package datetime

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// zoneDirs are the directories of the time zone database that the time package reads too.
var zoneDirs = [...]string{
	"/usr/share/zoneinfo/",
	"/usr/share/lib/zoneinfo/",
	"/usr/lib/locale/TZ/",
	"/etc/zoneinfo/",
}

func addPlatformZoneIDs(ids map[string]string) {}

// findZone loads the rules for an allowlisted IANA identifier in its database spelling.
func findZone(id string) loadedZone {
	target, isLink := zoneLinks[id]
	if !isLink {
		target = id
	}
	z, ok := findZoneInSources(target)
	if !ok && isLink {
		// An older database may have rules only under the link name.
		z, ok = findZoneInSources(id)
	}
	if !ok {
		return loadedZone{}
	}
	return loadedZone{
		id:      id,
		primary: primaryOfUTC(target),
		zone:    z,
		ok:      true,
	}
}

// findZoneInSources looks up the rules for name in zoneinfo directories and Go's time sources.
func findZoneInSources(name string) (Zone, bool) {
	if dir := os.Getenv("ZONEINFO"); dir != "" {
		if z, ok := findZoneInZip(dir, name); ok {
			return z, true
		}
		if z, ok := findZoneInDir(dir, name); ok {
			return z, true
		}
	}
	if runtime.GOOS != "windows" {
		for _, dir := range zoneDirs {
			if z, ok := findZoneInDir(dir, name); ok {
				return z, true
			}
		}
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return locationZone{
			loc: loc,
		}, true
	}
	return nil, false
}

const (
	zipEOCDSignature  = 0x06054b50
	zipCDSignature    = 0x02014b50
	zipLocalSignature = 0x04034b50
	zipMaxEOCDWindow  = 65535 + 22
	zipMaxCDSize      = 16 << 20
	zipMaxEntrySize   = 1 << 20
)

type zipEntry struct {
	localHeaderOffset int64
	size              uint32
}

type zipIndex struct {
	fileSize int64
	entries  map[string]zipEntry
}

var (
	zoneZipMu    sync.Mutex
	zoneZipCache = map[string]*zipIndex{}
)

func lookupZipIndex(zipPath string) (*zipIndex, bool) {
	zoneZipMu.Lock()
	defer zoneZipMu.Unlock()
	idx, ok := zoneZipCache[zipPath]
	return idx, ok
}

func storeZipIndex(zipPath string, idx *zipIndex) {
	zoneZipMu.Lock()
	defer zoneZipMu.Unlock()
	zoneZipCache[zipPath] = idx
}

func parseZipIndex(f *os.File, fileSize int64) (*zipIndex, bool) {
	if fileSize < 22 {
		return nil, false
	}
	winSize := min(fileSize, int64(zipMaxEOCDWindow))
	tailStart := fileSize - winSize
	tail := make([]byte, winSize)
	if _, err := f.ReadAt(tail, tailStart); err != nil {
		return nil, false
	}
	eocdIdx := -1
	for i := len(tail) - 22; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:i+4]) != zipEOCDSignature {
			continue
		}
		commentLen := int(binary.LittleEndian.Uint16(tail[i+20 : i+22]))
		if i+22+commentLen == len(tail) {
			eocdIdx = i
			break
		}
	}
	if eocdIdx < 0 {
		return nil, false
	}
	eocd := tail[eocdIdx : eocdIdx+22]
	diskNum := binary.LittleEndian.Uint16(eocd[4:6])
	cdDisk := binary.LittleEndian.Uint16(eocd[6:8])
	diskEntries := binary.LittleEndian.Uint16(eocd[8:10])
	totalEntries := binary.LittleEndian.Uint16(eocd[10:12])
	cdSize := uint64(binary.LittleEndian.Uint32(eocd[12:16]))
	cdOffset := uint64(binary.LittleEndian.Uint32(eocd[16:20]))
	if diskNum != 0 || cdDisk != 0 || diskEntries != totalEntries ||
		totalEntries == 0xffff || cdSize == 0xffffffff || cdOffset == 0xffffffff {
		return nil, false
	}
	eocdPos := uint64(tailStart) + uint64(eocdIdx)
	if cdSize > zipMaxCDSize || cdOffset > eocdPos || cdSize > eocdPos-cdOffset || uint64(totalEntries)*46 > cdSize {
		return nil, false
	}
	cd := make([]byte, cdSize)
	if _, err := f.ReadAt(cd, int64(cdOffset)); err != nil {
		return nil, false
	}
	entries := make(map[string]zipEntry, totalEntries)
	pos := 0
	for range totalEntries {
		if pos+46 > len(cd) {
			return nil, false
		}
		if binary.LittleEndian.Uint32(cd[pos:pos+4]) != zipCDSignature {
			return nil, false
		}
		flags := binary.LittleEndian.Uint16(cd[pos+8 : pos+10])
		method := binary.LittleEndian.Uint16(cd[pos+10 : pos+12])
		compSize := binary.LittleEndian.Uint32(cd[pos+20 : pos+24])
		uncompSize := binary.LittleEndian.Uint32(cd[pos+24 : pos+28])
		nameLen := int(binary.LittleEndian.Uint16(cd[pos+28 : pos+30]))
		extraLen := int(binary.LittleEndian.Uint16(cd[pos+30 : pos+32]))
		commentLen := int(binary.LittleEndian.Uint16(cd[pos+32 : pos+34]))
		localOffset := binary.LittleEndian.Uint32(cd[pos+42 : pos+46])
		next := pos + 46 + nameLen + extraLen + commentLen
		if next > len(cd) {
			return nil, false
		}
		if flags&1 == 0 && method == 0 && compSize == uncompSize &&
			uncompSize != 0xffffffff && localOffset != 0xffffffff &&
			uint64(localOffset) < cdOffset && uncompSize <= zipMaxEntrySize {
			name := string(cd[pos+46 : pos+46+nameLen])
			entries[name] = zipEntry{
				localHeaderOffset: int64(localOffset),
				size:              uncompSize,
			}
		}
		pos = next
	}
	if pos != len(cd) {
		return nil, false
	}
	return &zipIndex{
		fileSize: fileSize,
		entries:  entries,
	}, true
}

func readZipEntry(f *os.File, fileSize int64, entry zipEntry) ([]byte, bool) {
	if entry.localHeaderOffset < 0 || entry.localHeaderOffset+30 > fileSize {
		return nil, false
	}
	var hdr [30]byte
	if _, err := f.ReadAt(hdr[:], entry.localHeaderOffset); err != nil {
		return nil, false
	}
	if binary.LittleEndian.Uint32(hdr[0:4]) != zipLocalSignature {
		return nil, false
	}
	if binary.LittleEndian.Uint16(hdr[6:8])&1 != 0 {
		return nil, false
	}
	if binary.LittleEndian.Uint16(hdr[8:10]) != 0 {
		return nil, false
	}
	nameLen := int64(binary.LittleEndian.Uint16(hdr[26:28]))
	extraLen := int64(binary.LittleEndian.Uint16(hdr[28:30]))
	dataOffset := entry.localHeaderOffset + 30 + nameLen + extraLen
	if dataOffset < 0 || dataOffset > fileSize || int64(entry.size) > fileSize-dataOffset {
		return nil, false
	}
	data := make([]byte, entry.size)
	if _, err := f.ReadAt(data, dataOffset); err != nil {
		return nil, false
	}
	return data, true
}

// findZoneInZip loads rules for name from a Store-only zoneinfo zip archive at zipPath.
func findZoneInZip(zipPath, name string) (Zone, bool) {
	idx, cached := lookupZipIndex(zipPath)
	var f *os.File
	if !cached {
		var err error
		f, err = os.Open(zipPath)
		if err != nil {
			return nil, false
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return nil, false
		}
		if info.IsDir() {
			storeZipIndex(zipPath, nil)
			return nil, false
		}
		parsed, ok := parseZipIndex(f, info.Size())
		if !ok {
			storeZipIndex(zipPath, nil)
			return nil, false
		}
		storeZipIndex(zipPath, parsed)
		idx = parsed
	}
	if idx == nil {
		return nil, false
	}
	entry, ok := idx.entries[name]
	if !ok {
		return nil, false
	}
	if f == nil {
		var err error
		f, err = os.Open(zipPath)
		if err != nil {
			return nil, false
		}
		defer f.Close()
	}
	data, ok := readZipEntry(f, idx.fileSize, entry)
	if !ok {
		return nil, false
	}
	z, err := parseTZif(name, data)
	if err != nil {
		return nil, false
	}
	return z, true
}

func readZoneFile(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() > zipMaxEntrySize {
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(f, zipMaxEntrySize+1))
	if err != nil || len(data) > zipMaxEntrySize {
		return nil, false
	}
	return data, true
}

func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range len(a) {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if 'A' <= ca && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if 'A' <= cb && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

// findZoneInDir loads rules from dir, matching path components without regard to ASCII case.
func findZoneInDir(dir, name string) (Zone, bool) {
	if data, ok := readZoneFile(filepath.Join(dir, name)); ok {
		if z, err := parseTZif(name, data); err == nil {
			return z, true
		}
	}
	path := dir
	for elem := range strings.SplitSeq(name, "/") {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, false
		}
		found := ""
		for _, e := range entries {
			if e.Name() == elem {
				found = elem
				break
			}
			if found == "" && asciiEqualFold(e.Name(), elem) {
				found = e.Name()
			}
		}
		if found == "" {
			return nil, false
		}
		path = filepath.Join(path, found)
	}
	data, ok := readZoneFile(path)
	if !ok {
		return nil, false
	}
	z, err := parseTZif(name, data)
	if err != nil {
		return nil, false
	}
	return z, true
}

var (
	systemZoneOnce sync.Once
	systemZoneID   string
)

// localZoneName returns the IANA time zone identifier of [time.Local], or an empty string
// when it is not known.
func localZoneName() string {
	tz, ok := os.LookupEnv("TZ")
	if ok {
		tz = strings.TrimPrefix(tz, ":")
		if tz == "" {
			return "UTC"
		}
		if !filepath.IsAbs(tz) {
			return tz
		}
		return zoneNameFromPath(tz)
	}
	systemZoneOnce.Do(func() {
		systemZoneID = systemZoneName()
	})
	return systemZoneID
}

// zoneNameFromPath returns the identifier of the time zone file at path, which is the part
// after a directory named zoneinfo.
func zoneNameFromPath(path string) string {
	path = filepath.ToSlash(path)
	for end := len(path); ; {
		i := strings.LastIndex(path[:end], "zoneinfo/")
		if i < 0 {
			return ""
		}
		if i == 0 || path[i-1] == '/' {
			return path[i+len("zoneinfo/"):]
		}
		end = i
	}
}

func platformZoneName(tz TimeZone) string {
	return ""
}
