// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ignore

// This program builds Unicode normalization tables from the Unicode Character Database.
package main

import (
	"bytes"
	"encoding/binary"
	"log"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hajimehoshi/ekuma/internal/unicode/datafile"
)

func read(name string) string {
	b, err := datafile.ReadUnicode("ucd/" + name)
	if err != nil {
		log.Fatal(err)
	}
	return string(b)
}

func number(s string, base int) uint32 {
	n, err := strconv.ParseUint(s, base, 32)
	if err != nil {
		log.Fatal(err)
	}
	return uint32(n)
}

func readDerivedProperties(properties []uint32) map[uint32]bool {
	// Low byte: CCC. Next four bits: non-Yes quick checks for NFC, NFD,
	// NFKC, NFKD. Bit 12: compatibility mapping. High half: mapping offset.
	excluded := map[uint32]bool{}
	checks := map[string]uint32{
		"NFC_QC":  1 << 8,
		"NFD_QC":  1 << 9,
		"NFKC_QC": 1 << 10,
		"NFKD_QC": 1 << 11,
	}
	for line := range strings.Lines(read("DerivedNormalizationProps.txt")) {
		line, _, _ = strings.Cut(line, "#")
		fields := strings.Split(line, ";")
		if len(fields) < 2 {
			continue
		}
		property := strings.TrimSpace(fields[1])
		mask := checks[property]
		if mask == 0 && property != "Full_Composition_Exclusion" {
			continue
		}
		lo, hi, ranged := strings.Cut(strings.TrimSpace(fields[0]), "..")
		if !ranged {
			hi = lo
		}
		if mask != 0 && (len(fields) < 3 || (strings.TrimSpace(fields[2]) != "M" && strings.TrimSpace(fields[2]) != "N")) {
			log.Fatalf("unexpected quick check: %s", line)
		}
		for r, end := number(lo, 16), number(hi, 16); r <= end; r++ {
			if mask != 0 {
				properties[r] |= mask
			} else {
				excluded[r] = true
			}
		}
	}
	return excluded
}

func readMappings(properties []uint32, excluded map[uint32]bool) ([]byte, map[uint64]uint32) {
	mappings := []byte{0}
	offsets := map[string]uint32{}
	compositions := map[uint64]uint32{}
	for line := range strings.Lines(read("UnicodeData.txt")) {
		fields := strings.Split(line, ";")
		r := number(fields[0], 16)
		properties[r] |= number(fields[3], 10)
		parts := strings.Fields(fields[5])
		if len(parts) == 0 {
			continue
		}
		compat := strings.HasPrefix(parts[0], "<")
		if compat {
			properties[r] |= 1 << 12
			parts = parts[1:]
		}
		var mapping []rune
		for _, part := range parts {
			mapping = append(mapping, rune(number(part, 16)))
		}
		s := string(mapping)
		offset, ok := offsets[s]
		if !ok {
			if len(s) > math.MaxUint8 || len(mappings) > math.MaxUint16 {
				log.Fatal("decomposition mapping exceeds table format")
			}
			offset = uint32(len(mappings))
			offsets[s] = offset
			mappings = append(mappings, byte(len(s)))
			mappings = append(mappings, s...)
		}
		properties[r] |= offset << 16
		if !compat && len(mapping) == 2 && !excluded[r] {
			key := uint64(mapping[0])<<21 | uint64(mapping[1])
			compositions[key] = r
		}
	}
	return mappings, compositions
}

func encodeTables(properties []uint32, mappings []byte, compositions map[uint64]uint32) []byte {
	// 3-stage trie: 11-bit top index (uint8) -> 6-bit mid index (uint16) -> 4-bit leaf block (uint32).
	const (
		leafSize = 16
		midSize  = 64
	)
	var leafBlocks []byte
	leafIDs := map[[leafSize]uint32]uint16{}
	midEntries := make([]uint16, 0, len(properties)/leafSize)
	for block := range slices.Chunk(properties, leafSize) {
		key := [leafSize]uint32(block)
		id, ok := leafIDs[key]
		if !ok {
			if len(leafIDs) > math.MaxUint16 {
				log.Fatal("too many leaf blocks")
			}
			id = uint16(len(leafIDs))
			leafIDs[key] = id
			for _, prop := range block {
				leafBlocks = binary.LittleEndian.AppendUint32(leafBlocks, prop)
			}
		}
		midEntries = append(midEntries, id)
	}

	var topIndex, midBlocks []byte
	midIDs := map[[midSize]uint16]uint8{}
	for block := range slices.Chunk(midEntries, midSize) {
		key := [midSize]uint16(block)
		id, ok := midIDs[key]
		if !ok {
			if len(midIDs) > math.MaxUint8 {
				log.Fatal("too many mid blocks")
			}
			id = uint8(len(midIDs))
			midIDs[key] = id
			for _, leafID := range block {
				midBlocks = binary.LittleEndian.AppendUint16(midBlocks, leafID)
			}
		}
		topIndex = append(topIndex, id)
	}

	var pairs []byte
	for _, key := range slices.Sorted(maps.Keys(compositions)) {
		entry := key<<21 | uint64(compositions[key])
		pairs = binary.LittleEndian.AppendUint64(pairs, entry)
	}
	// Header: byte offsets of the leaf blocks, mapping strings, and composition pairs.
	var header []byte
	leafStart := 12 + len(topIndex) + len(midBlocks)
	mappingsStart := leafStart + len(leafBlocks)
	pairsStart := mappingsStart + len(mappings)
	header = binary.LittleEndian.AppendUint32(header, uint32(leafStart))
	header = binary.LittleEndian.AppendUint32(header, uint32(mappingsStart))
	header = binary.LittleEndian.AppendUint32(header, uint32(pairsStart))
	return bytes.Join([][]byte{header, topIndex, midBlocks, leafBlocks, mappings, pairs}, nil)
}

func main() {
	properties := make([]uint32, utf8.MaxRune+1)
	excluded := readDerivedProperties(properties)
	mappings, compositions := readMappings(properties, excluded)
	data := encodeTables(properties, mappings, compositions)
	if err := os.WriteFile("tables.bin", data, 0o644); err != nil {
		log.Fatal(err)
	}
}
