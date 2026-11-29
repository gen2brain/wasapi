package wasapi

import (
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
