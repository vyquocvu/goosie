package browser

func WindowExtentDecision(lastW, lastH int32, outW, outH int, hasOut bool, chromeW int, hasChrome bool, scale int32) (int32, int32) {
	if lastW > 0 && lastH > 0 {
		return lastW, lastH
	}
	if hasOut {
		return int32(outW), int32(outH)
	}
	if hasChrome {
		return int32(chromeW), int32(chromeW) * 3 / 4
	}
	return 800 * scale, 600 * scale
}
