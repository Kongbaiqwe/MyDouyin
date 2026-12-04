package media

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// HEVC from ByteDance's encoder (红果's episodes, #52) declares Level 6.2,
// the level of 8K, in its hvcC and its VPS and SPS, though it is 1080p at
// most. A decoder that decodes less than the level a stream declares may
// refuse it, as players did AMD's encoder's 6.2 until OBS and Sunshine
// declared less; on the AMD card of #52 every episode fails, the HEVC Video
// Extension installed, while NVIDIA's decoder ignores the level (it plays
// the same episode declared 6.2, or 255). A picture no larger than Level 4's
// largest (1080p) fits Level 5.1 with as many pictures in its decoder's
// buffer as the standard allows (16) and at up to 257 frames a second, so
// where such a stream declares more than 5.1, the hvcC Media Foundation
// reads declares 5.1.
const (
	hevcLevel51         = 153 // general_level_idc of Level 5.1
	hevcLevel4MaxLumaPs = 2228224
)

// lowerHEVCLevel declares cfg, the HEVCDecoderConfigurationRecord of a w×h
// stream, and the VPS and SPS in it, Level 5.1 where they declare more and
// the picture fits it.
func lowerHEVCLevel(cfg []byte, w, h int) {
	if len(cfg) < 23 || cfg[12] <= hevcLevel51 || w <= 0 || h <= 0 || w*h > hevcLevel4MaxLumaPs {
		return
	}
	cfg[12] = hevcLevel51
	p := 23
	for range cfg[22] {
		if p+3 > len(cfg) {
			return
		}
		typ := cfg[p] & 0x3f
		n := int(binary.BigEndian.Uint16(cfg[p+1:]))
		p += 3
		for range n {
			if p+2 > len(cfg) {
				return
			}
			size := int(binary.BigEndian.Uint16(cfg[p:]))
			p += 2
			if p+size > len(cfg) {
				return
			}
			lowerNALLevel(cfg[p:p+size], typ)
			p += size
		}
	}
}

// lowerNALLevel declares nal, a VPS or SPS, Level 5.1 where it declares
// more. general_level_idc follows the 2-byte NAL header, the VPS's 4 bytes
// or the SPS's 1 byte of fields before profile_tier_level, and the general
// profile's 11.
func lowerNALLevel(nal []byte, typ byte) {
	var at int
	switch typ {
	case 32: // VPS
		at = 2 + 4 + 11
	case 33: // SPS
		at = 2 + 1 + 11
	default:
		return
	}
	if i := rbspByte(nal, at); i >= 0 && nal[i] > hevcLevel51 {
		nal[i] = hevcLevel51
	}
}

// rbspByte is the index in nal of the n-th byte of its RBSP, past the
// emulation prevention bytes (the 03 of 00 00 03), or -1.
func rbspByte(nal []byte, n int) int {
	zeros := 0
	for i, b := range nal {
		if zeros >= 2 && b == 3 {
			zeros = 0
			continue
		}
		if n == 0 {
			return i
		}
		n--
		if b == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return -1
}

// lowerEntryHEVCLevel keeps the sample description beside the measured change
// for the player that will consume it (including preloaded episodes).
func lowerEntryHEVCLevel(cfg, entry []byte, format [4]byte) string {
	w, h := int(binary.BigEndian.Uint16(entry[24:])), int(binary.BigEndian.Uint16(entry[26:]))
	if !VideoDiag() {
		lowerHEVCLevel(cfg, w, h)
		return ""
	}
	if len(cfg) < 13 {
		return fmt.Sprintf(" entry=%q size=%dx%d general_level_idc=unknown rewrite=false", format, w, h)
	}
	before := cfg[12]
	lowerHEVCLevel(cfg, w, h)
	return fmt.Sprintf(" entry=%q size=%dx%d general_level_idc=%d->%d rewrite=%t", format, w, h, before, cfg[12], before != cfg[12])
}

// lowerInitHEVCLevel applies lowerHEVCLevel, in place, to each HEVC sample
// entry of init, at the size the entry gives.
func lowerInitHEVCLevel(init []byte) string {
	var diag strings.Builder
	entries, payload := findInitStsdEntries(init)
	for _, e := range entries {
		switch string(e.typ[:]) {
		case "hvc1", "hev1", "dvh1", "dvhe":
		default:
			continue
		}
		ep := e.payload(payload, 0)
		if len(ep) < 78 {
			continue
		}
		diag.WriteString(lowerEntryHEVCLevel(sampleEntryChild(ep, 78, "hvcC"), ep, e.typ))
	}
	return diag.String()
}
