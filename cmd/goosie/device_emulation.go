package main

import (
	"fmt"
	"os"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/frame"
)

type DevicePreset = browser.DevicePreset

var DevicePresets = browser.DevicePresets()

func DevicePresetByID(id string) *DevicePreset {
	return browser.DevicePresetByID(id)
}

func (f *framePath) ActiveEmulation() *DevicePreset {
	return f.emulationPreset
}

func (f *framePath) SetDeviceEmulation(preset *DevicePreset) {
	f.emulationPreset = preset
	if f.tabMgr == nil {
		return
	}
	tab := f.tabMgr.Active()
	if tab == nil || tab.Session() == nil {
		return
	}
	reflowW := float32(f.contentWidth())
	if preset != nil {
		reflowW = float32(preset.Width)
	}
	if err := tab.Session().Reflow(reflowW); err != nil {
		fmt.Fprintln(os.Stderr, "goosie: emulation reflow:", err)
		return
	}
	f.repaintTab(tab, frame.Rect{})
}

func (f *framePath) cycleDeviceEmulation() {
	if f.emulationPreset == nil {
		f.SetDeviceEmulation(&DevicePresets[0])
		return
	}
	for i := range DevicePresets {
		if DevicePresets[i].ID == f.emulationPreset.ID {
			if i+1 < len(DevicePresets) {
				f.SetDeviceEmulation(&DevicePresets[i+1])
			} else {
				f.SetDeviceEmulation(nil)
			}
			return
		}
	}
	f.SetDeviceEmulation(nil)
}
