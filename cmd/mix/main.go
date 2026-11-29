//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/gen2brain/wasapi"
)

func main() {
	var (
		device  string
		capture bool
		volume  float64
		mute    string
	)

	flag.StringVar(&device, "device", "", "Device ID (default: the default device)")
	flag.BoolVar(&capture, "capture", false, "Use the default capture device")
	flag.Float64Var(&volume, "volume", -1, "Set the master volume, 0 to 1")
	flag.StringVar(&mute, "mute", "", "Set mute: on or off")
	flag.Parse()

	flow := wasapi.Render
	if capture {
		flow = wasapi.Capture
	}

	m, err := wasapi.OpenMixer(device, flow)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer m.Close()

	if volume >= 0 {
		if err := m.SetVolume(float32(volume)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	if mute == "on" || mute == "off" {
		if err := m.SetMute(mute == "on"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}

	v, _ := m.Volume()
	db, _ := m.VolumeDB()
	muted, _ := m.Mute()
	lo, hi, step, _ := m.Range()
	n, _ := m.Channels()

	fmt.Printf("volume %.0f%% (%.2f dB, range %.2f..%.2f step %.3f), muted %v\n", v*100, db, lo, hi, step, muted)

	for i := range n {
		c, _ := m.ChannelVolume(i)
		fmt.Printf("  channel %d: %.0f%%\n", i, c*100)
	}

	sessions, err := m.Sessions()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, s := range sessions {
		sv, _ := s.Volume()
		sm, _ := s.Mute()
		fmt.Printf("  session %-30q pid %-6d %-8s volume %.0f%% muted %v\n", s.Name, s.ProcessID, s.State, sv*100, sm)
		_ = s.Close()
	}
}
