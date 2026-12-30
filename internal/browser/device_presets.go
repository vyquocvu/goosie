package browser

type DevicePreset struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Width     int     `json:"width"`
	Height    int     `json:"height"`
	DPR       float32 `json:"dpr"`
	UserAgent string  `json:"userAgent,omitempty"`
	Mobile    bool    `json:"mobile"`
}

func DevicePresets() []DevicePreset {
	return []DevicePreset{
		{
			ID:        "iphone-15-pro",
			Name:      "iPhone 15 Pro",
			Width:     393,
			Height:    852,
			DPR:       3.0,
			UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1 Goosie/0.2.0",
			Mobile:    true,
		},
		{
			ID:        "pixel-7",
			Name:      "Google Pixel 7",
			Width:     412,
			Height:    915,
			DPR:       2.625,
			UserAgent: "Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/116.0.0.0 Mobile Safari/537.36 Goosie/0.2.0",
			Mobile:    true,
		},
		{
			ID:        "ipad-air",
			Name:      "iPad Air",
			Width:     820,
			Height:    1180,
			DPR:       2.0,
			UserAgent: "Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1 Goosie/0.2.0",
			Mobile:    true,
		},
	}
}

func DevicePresetByID(id string) *DevicePreset {
	list := DevicePresets()
	for i := range list {
		if list[i].ID == id {
			return &list[i]
		}
	}
	return nil
}
