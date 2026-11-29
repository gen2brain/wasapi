package wasapi

import (
	"math"
	"os"
	"testing"
	"time"
)

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.01 }

func openMixer(t *testing.T, flow Flow) *Mixer {
	t.Helper()
	needDevice(t, flow)

	m, err := OpenMixer("", flow)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = m.Close() })

	vol, err := m.Volume()
	if err != nil {
		t.Fatal(err)
	}

	mute, err := m.Mute()
	if err != nil {
		t.Fatal(err)
	}

	n, err := m.Channels()
	if err != nil {
		t.Fatal(err)
	}

	chans := make([]float32, n)
	for i := range chans {
		if chans[i], err = m.ChannelVolume(i); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		_ = m.SetVolume(vol)

		for i, v := range chans {
			_ = m.SetChannelVolume(i, v)
		}

		_ = m.SetMute(mute)
	})

	return m
}

func TestMixerVolume(t *testing.T) {
	for _, flow := range []Flow{Render, Capture} {
		t.Run(flow.String(), func(t *testing.T) {
			m := openMixer(t, flow)

			minDB, maxDB, stepDB, err := m.Range()
			if err != nil {
				t.Fatal(err)
			}

			n, _ := m.Channels()
			step, steps, err := m.Step()
			if err != nil {
				t.Fatal(err)
			}

			t.Logf("%d channels, range %.2f..%.2f dB step %.3f, step %d of %d", n, minDB, maxDB, stepDB, step, steps)

			if minDB >= maxDB || n < 1 {
				t.Fatalf("range %v..%v, %d channels", minDB, maxDB, n)
			}

			for _, v := range []float32{0.3, 0.75, 0} {
				if err := m.SetVolume(v); err != nil {
					t.Fatal(err)
				}

				if got, err := m.Volume(); err != nil || !near(got, v) {
					t.Errorf("volume %v after SetVolume(%v), %v", got, v, err)
				}
			}

			db := minDB + (maxDB-minDB)/2
			if err := m.SetVolumeDB(db); err != nil {
				t.Fatal(err)
			}

			if got, err := m.VolumeDB(); err != nil || math.Abs(float64(got-db)) > float64(stepDB)+0.01 {
				t.Errorf("volume %v dB after SetVolumeDB(%v), %v", got, db, err)
			}

			if n >= 2 {
				if err := m.SetVolume(0.8); err != nil {
					t.Fatal(err)
				}

				if err := m.SetChannelVolume(1, 0.4); err != nil {
					t.Fatal(err)
				}

				c0, _ := m.ChannelVolume(0)
				c1, err := m.ChannelVolume(1)

				if err != nil || !near(c1, 0.4) || !near(c0, 0.8) {
					t.Errorf("channels %v %v after SetChannelVolume(1, 0.4), %v", c0, c1, err)
				}
			}

			if err := m.SetVolume(0.5); err != nil {
				t.Fatal(err)
			}

			before, _, _ := m.Step()

			if err := m.StepUp(); err != nil {
				t.Fatal(err)
			}

			after, _, _ := m.Step()
			if after != before+1 {
				t.Errorf("step %d after StepUp from %d", after, before)
			}

			if err := m.StepDown(); err != nil {
				t.Fatal(err)
			}

			for _, mute := range []bool{true, false} {
				if err := m.SetMute(mute); err != nil {
					t.Fatal(err)
				}

				if got, err := m.Mute(); err != nil || got != mute {
					t.Errorf("mute %v after SetMute(%v), %v", got, mute, err)
				}
			}
		})
	}
}

func TestMixerMeterAndSessions(t *testing.T) {
	m := openMixer(t, Render)

	if err := m.SetVolume(0.5); err != nil {
		t.Fatal(err)
	}

	if err := m.SetMute(false); err != nil {
		t.Fatal(err)
	}

	s, err := OpenPlayback("", Config{Rate: 48000, Channels: 2, Format: F32})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	go func() {
		_, _ = s.Write(tone(s.Config(), 440, 1500*time.Millisecond, 0.5))
	}()

	time.Sleep(400 * time.Millisecond)

	peak, err := m.Peak()
	if err != nil {
		t.Fatal(err)
	}

	peaks, err := m.ChannelPeaks()
	if err != nil {
		t.Fatal(err)
	}

	n, _ := m.Channels()
	t.Logf("peak %.4f, channel peaks %v", peak, peaks)

	if peak <= 0 || len(peaks) != n {
		t.Errorf("peak %v with %d channel peaks (endpoint has %d channels)", peak, len(peaks), n)
	}

	sessions, err := m.Sessions()
	if err != nil {
		t.Fatal(err)
	}

	var mine *Session

	for _, ss := range sessions {
		t.Logf("session %q pid %d %s system %v", ss.Name, ss.ProcessID, ss.State, ss.System)

		if ss.ProcessID == uint32(os.Getpid()) && ss.State == SessionActive {
			mine = ss
		}
	}

	defer func() {
		for _, ss := range sessions {
			_ = ss.Close()
		}
	}()

	if mine == nil {
		t.Fatal("own playing session not listed")
	}

	defer func() {
		_ = s.SetMute(false)
		_ = s.SetVolume(1)
	}()

	if err := mine.SetVolume(0.25); err != nil {
		t.Fatal(err)
	}

	if v, err := s.Volume(); err != nil || !near(v, 0.25) {
		t.Errorf("stream volume %v after setting its session to 0.25, %v", v, err)
	}

	if err := s.SetMute(true); err != nil {
		t.Fatal(err)
	}

	if mute, err := mine.Mute(); err != nil || !mute {
		t.Errorf("session mute %v after muting the stream, %v", mute, err)
	}
}
