package wasapi

import (
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestWatchVolume(t *testing.T) {
	m := openMixer(t, Render)

	wm, err := OpenMixer("", Render)
	if err != nil {
		t.Fatal(err)
	}

	ch, err := wm.Watch()
	if err != nil {
		t.Fatal(err)
	}

	for _, v := range []float32{0.42, 0.61} {
		if err := m.SetVolume(v); err != nil {
			t.Fatal(err)
		}

		deadline := time.After(2 * time.Second)

	wait:
		for {
			select {
			case e := <-ch:
				t.Logf("volume event %+v", e)

				if near(e.Volume, v) {
					if len(e.Channels) == 0 {
						t.Errorf("event without channels: %+v", e)
					}

					break wait
				}
			case <-deadline:
				t.Fatalf("no volume event for %v", v)
			}
		}
	}

	if err := m.SetMute(false); err != nil {
		t.Fatal(err)
	}

	for len(ch) > 0 {
		<-ch
	}

	if err := m.SetMute(true); err != nil {
		t.Fatal(err)
	}

	select {
	case e := <-ch:
		if !e.Mute {
			t.Errorf("mute event %+v", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no mute event")
	}

	if err := wm.Close(); err != nil {
		t.Fatal(err)
	}

	for range ch {
	}
}

func TestWatchDevices(t *testing.T) {
	for range 3 {
		w, err := WatchDevices()
		if err != nil {
			t.Fatal(err)
		}

		select {
		case e := <-w.C:
			t.Logf("device event %+v", e)
		case <-time.After(100 * time.Millisecond):
		}

		if err := w.Close(); err != nil {
			t.Fatal(err)
		}

		if _, ok := <-w.C; ok {
			t.Error("channel open after Close")
		}
	}
}

func blockedIO(s *Stream, flow Flow) chan error {
	errc := make(chan error, 1)

	go func() {
		buf := make([]byte, 10*s.Config().Rate*s.Config().FrameSize())

		var err error
		if flow == Capture {
			_, err = s.Read(buf)
		} else {
			_, err = s.Write(buf)
		}

		errc <- err
	}()

	return errc
}

func exclusiveFormat(t *testing.T, flow Flow) Config {
	t.Helper()

	for _, rate := range []int{48000, 44100, 16000} {
		for _, ch := range []int{2, 1} {
			for _, f := range []Format{S16, S24In32} {
				c := Config{Rate: rate, Channels: ch, Format: f, Exclusive: true}
				if ok, err := IsSupported("", flow, c); err == nil && ok {
					return c
				}
			}
		}
	}

	t.Skipf("no exclusive %s format", flow)

	return Config{}
}

func TestDeviceInvalidated(t *testing.T) {
	for _, flow := range []Flow{Render, Capture} {
		t.Run(flow.String(), func(t *testing.T) {
			needDevice(t, flow)

			xc := exclusiveFormat(t, flow)

			open := OpenPlayback
			if flow == Capture {
				open = OpenCapture
			}

			s, err := open("", Config{})
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			errc := blockedIO(s, flow)

			time.Sleep(300 * time.Millisecond)

			x, err := open("", xc)
			if err != nil {
				t.Fatalf("exclusive open: %v", err)
			}
			defer x.Close()

			select {
			case err := <-errc:
				t.Logf("shared %s after an exclusive open: %v", flow, err)

				if !errors.Is(err, ErrDeviceInvalidated) {
					t.Errorf("got %v, want ErrDeviceInvalidated", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("shared stream kept running under an exclusive one")
			}

			if _, err := s.Write(make([]byte, s.Config().FrameSize())); flow == Render && !errors.Is(err, ErrDeviceInvalidated) {
				t.Errorf("write after invalidation: %v", err)
			}
		})
	}
}

func TestServiceRestart(t *testing.T) {
	if os.Getenv("WASAPI_SERVICE_TEST") == "" {
		t.Skip("set WASAPI_SERVICE_TEST=1 to restart the Windows audio service")
	}

	needDevice(t, Render)

	s, err := OpenPlayback("", Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	errc := blockedIO(s, Render)

	time.Sleep(300 * time.Millisecond)

	script := `$deps = Get-Service audiosrv -DependentServices | Where-Object Status -eq Running
Stop-Service audiosrv -Force
Start-Service audiosrv
foreach ($d in $deps) { Start-Service $d.Name }`

	out, err := exec.Command("powershell", "-NoProfile", "-Command", script).CombinedOutput()
	if err != nil {
		t.Fatalf("restart audiosrv: %v %s", err, out)
	}

	select {
	case err := <-errc:
		t.Logf("write across an audio service restart: %v", err)

		if !errors.Is(err, ErrDeviceInvalidated) {
			t.Errorf("got %v, want ErrDeviceInvalidated", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stream did not fail across the service restart")
	}

	time.Sleep(2 * time.Second)

	s2, err := OpenPlayback("", Config{})
	if err != nil {
		t.Fatalf("reopen after the restart: %v", err)
	}

	if _, err := s2.Write(tone(s2.Config(), 440, 200*time.Millisecond, 0.05)); err != nil {
		t.Errorf("write after reopening: %v", err)
	}

	_ = s2.Close()
}
