package wasapi

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

func tone(c Config, freq float64, d time.Duration, amp float64) []byte {
	frames := int(d * time.Duration(c.Rate) / time.Second)
	b := make([]byte, 0, frames*c.FrameSize())

	for i := range frames {
		v := amp * math.Sin(2*math.Pi*freq*float64(i)/float64(c.Rate))

		for range c.Channels {
			switch c.Format {
			case S16:
				b = binary.LittleEndian.AppendUint16(b, uint16(int16(v*32767)))
			case S24:
				x := int32(v * 8388607)
				b = append(b, byte(x), byte(x>>8), byte(x>>16))
			case S24In32:
				b = binary.LittleEndian.AppendUint32(b, uint32(int32(v*8388607)<<8))
			case S32:
				b = binary.LittleEndian.AppendUint32(b, uint32(int32(v*2147483647)))
			case F32:
				b = binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(v)))
			}
		}
	}

	return b
}

func needDevice(t *testing.T, flow Flow) {
	t.Helper()

	devs, err := Devices(flow, StateActive)
	if err != nil {
		t.Fatal(err)
	}

	if len(devs) == 0 {
		t.Skipf("no active %s device", flow)
	}
}

func TestMixFormat(t *testing.T) {
	needDevice(t, Render)

	c, err := MixFormat("", Render)
	if err != nil {
		t.Fatal(err)
	}

	if c.Rate <= 0 || c.Channels <= 0 || c.Format == FormatUnknown {
		t.Fatalf("mix format %+v", c)
	}

	t.Logf("render mix format %d Hz %d ch %s", c.Rate, c.Channels, c.Format)
}

func TestPlayback(t *testing.T) {
	needDevice(t, Render)

	for _, c := range []Config{
		{Rate: 44100, Channels: 2, Format: S16},
		{Rate: 48000, Channels: 1, Format: F32},
		{Rate: 22050, Channels: 2, Format: S24},
		{Rate: 96000, Channels: 2, Format: S32},
	} {
		t.Run(c.Format.String(), func(t *testing.T) {
			s, err := OpenPlayback("", c)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			d := 700 * time.Millisecond
			data := tone(c, 440, d, 0.05)

			start := time.Now()

			n, err := s.Write(data)
			if err != nil || n != len(data) {
				t.Fatalf("write %d of %d: %v", n, len(data), err)
			}

			pos, err := s.Position()
			if err != nil {
				t.Fatal(err)
			}

			if err := s.Drain(); err != nil {
				t.Fatal(err)
			}

			el := time.Since(start)
			if el < d-s.Config().Buffer-50*time.Millisecond || el > d+300*time.Millisecond {
				t.Errorf("played %v of audio in %v (buffer %d frames)", d, el, s.BufferFrames())
			}

			frames := uint64(len(data) / c.FrameSize())
			if pos > frames {
				t.Errorf("position %d after write, beyond %d frames", pos, frames)
			}

			t.Logf("%d Hz %d ch %s: %v, buffer %d frames, position at end of write %d of %d", c.Rate, c.Channels, c.Format, el, s.BufferFrames(), pos, frames)
		})
	}
}

func goertzel(x []float64, freq, rate float64) float64 {
	w := 2 * math.Pi * freq / rate
	c := 2 * math.Cos(w)

	var s1, s2 float64
	for _, v := range x {
		s1, s2 = v+c*s1-s2, s1
	}

	p := s1*s1 + s2*s2 - c*s1*s2

	return math.Sqrt(p) * 2 / float64(len(x))
}

func sineFit(t *testing.T, x []float64, freq, rate float64, amp float64) {
	t.Helper()

	on := 0
	for on < len(x) && math.Abs(x[on]) < amp/2 {
		on++
	}

	end := len(x) - 1
	for end > on && math.Abs(x[end]) < amp/2 {
		end--
	}

	win := int(rate) / 100
	from, to := on+2*win, end-2*win

	if to-from < 10*win {
		t.Fatalf("tone from sample %d to %d is too short to analyse", on, end)
	}

	w := 2 * math.Pi * freq / rate

	var (
		phase0                   float64
		minA, maxA, jump, maxRes = math.Inf(1), 0.0, 0.0, 0.0
	)

	for k := from; k+win <= to; k += win {
		var ss, sc, cc, xs, xc float64

		for i := k; i < k+win; i++ {
			sn, cs := math.Sin(w*float64(i)), math.Cos(w*float64(i))
			ss += sn * sn
			sc += sn * cs
			cc += cs * cs
			xs += x[i] * sn
			xc += x[i] * cs
		}

		det := ss*cc - sc*sc
		a := (xs*cc - xc*sc) / det
		b := (xc*ss - xs*sc) / det
		g := math.Hypot(a, b)
		ph := math.Atan2(b, a)

		var res float64
		for i := k; i < k+win; i++ {
			e := x[i] - a*math.Sin(w*float64(i)) - b*math.Cos(w*float64(i))
			res += e * e
		}

		minA, maxA = min(minA, g), max(maxA, g)
		maxRes = max(maxRes, math.Sqrt(res/float64(win))/g)

		if k == from {
			phase0 = ph
		} else {
			d := math.Remainder(ph-phase0, 2*math.Pi)
			jump = max(jump, math.Abs(d))
		}
	}

	t.Logf("tone %d..%d: amplitude %.4f..%.4f, max phase drift %.4f rad, max relative residual %.4f", on, end, minA, maxA, jump, maxRes)

	if jump > 0.02 || maxRes > 0.05 || minA < amp/2 || maxA > amp*2 {
		t.Errorf("glitched or distorted tone: amplitude %.4f..%.4f, phase drift %.4f, residual %.4f", minA, maxA, jump, maxRes)
	}
}

func f32Mono(b []byte, ch int) []float64 {
	out := make([]float64, len(b)/(4*ch))
	for i := range out {
		out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4*ch:])))
	}

	return out
}

func TestLoopback(t *testing.T) {
	needDevice(t, Render)

	mix, err := MixFormat("", Render)
	if err != nil {
		t.Fatal(err)
	}

	lc := Config{Rate: mix.Rate, Channels: mix.Channels, Format: F32}

	cap, err := OpenLoopback("", lc)
	if err != nil {
		t.Fatal(err)
	}
	defer cap.Close()

	play, err := OpenPlayback("", Config{Rate: 44100, Channels: 2, Format: S16})
	if err != nil {
		t.Fatal(err)
	}
	defer play.Close()

	done := make(chan error, 1)
	go func() {
		if _, err := play.Write(tone(play.Config(), 1000, 800*time.Millisecond, 0.25)); err != nil {
			done <- err

			return
		}

		done <- play.Drain()
	}()

	buf := make([]byte, lc.Rate*lc.FrameSize()*6/10)

	if _, err := cap.Read(buf); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	sineFit(t, f32Mono(buf, lc.Channels), 1000, float64(lc.Rate), 0.25)

	x := f32Mono(buf, lc.Channels)[lc.Rate/5:]
	a1k := goertzel(x, 1000, float64(lc.Rate))
	a700 := goertzel(x, 700, float64(lc.Rate))

	t.Logf("loopback %d Hz: 1 kHz amplitude %.4f, 700 Hz %.6f, discontinuities %d", lc.Rate, a1k, a700, cap.Discontinuities())

	if a1k < 0.01 || a1k < 50*a700 {
		t.Errorf("1 kHz tone not found in loopback capture: %.4f vs %.6f", a1k, a700)
	}
}

func TestCapture(t *testing.T) {
	needDevice(t, Capture)

	s, err := OpenCapture("", Config{Rate: 48000, Channels: 1, Format: F32})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	buf := make([]byte, 48000*4/2)
	start := time.Now()

	if _, err := s.Read(buf); err != nil {
		t.Fatal(err)
	}

	el := time.Since(start)

	var rms float64
	for _, v := range f32Mono(buf, 1) {
		rms += v * v
	}

	rms = math.Sqrt(rms / float64(len(buf)/4))

	t.Logf("captured 500 ms in %v, rms %.6f, discontinuities %d", el, rms, s.Discontinuities())

	if el < 400*time.Millisecond || el > 900*time.Millisecond {
		t.Errorf("500 ms of capture took %v", el)
	}
}

func TestCloseUnblocks(t *testing.T) {
	needDevice(t, Render)

	s, err := OpenLoopback("", Config{})
	if err != nil {
		t.Fatal(err)
	}

	errc := make(chan error, 1)
	go func() {
		_, err := s.Read(make([]byte, 10*s.Config().Rate*s.Config().FrameSize()))
		errc <- err
	}()

	time.Sleep(200 * time.Millisecond)

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	select {
	case err := <-errc:
		if err != ErrClosed {
			t.Errorf("read after close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Read did not return after Close")
	}
}

func TestExclusive(t *testing.T) {
	needDevice(t, Render)

	var ok []Config

	for _, rate := range []int{44100, 48000, 96000} {
		for _, f := range []Format{S16, S24, S24In32, S32, F32} {
			c := Config{Rate: rate, Channels: 2, Format: f}

			yes, err := IsSupported("", Render, c)
			if err != nil {
				t.Fatal(err)
			}

			if yes {
				ok = append(ok, c)
			}
		}
	}

	t.Logf("exclusive formats: %v", ok)

	if len(ok) == 0 {
		t.Skip("no exclusive format")
	}

	for _, c := range ok[:min(len(ok), 3)] {
		c.Exclusive = true

		t.Run(fmt.Sprintf("%d_%s", c.Rate, c.Format), func(t *testing.T) {
			s, err := OpenPlayback("", c)
			if errors.Is(err, ErrExclusiveNotAllowed) || errors.Is(err, ErrDeviceInUse) {
				t.Skip(err)
			}

			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()

			d := 500 * time.Millisecond
			start := time.Now()

			if _, err := s.Write(tone(c, 660, d, 0.05)); err != nil {
				t.Fatal(err)
			}

			if err := s.Drain(); err != nil {
				t.Fatal(err)
			}

			el := time.Since(start)
			t.Logf("buffer %d frames (%v), played %v in %v", s.BufferFrames(), s.Config().Buffer, d, el)

			if el < d-2*s.Config().Buffer-20*time.Millisecond || el > d+200*time.Millisecond {
				t.Errorf("played %v in %v", d, el)
			}
		})
	}
}

func TestLowLatency(t *testing.T) {
	needDevice(t, Render)

	mix, err := MixFormat("", Render)
	if err != nil {
		t.Fatal(err)
	}

	c := mix
	c.LowLatency = true

	s, err := OpenPlayback("", c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	lc := Config{Rate: mix.Rate, Channels: mix.Channels, Format: F32}

	cap, err := OpenLoopback("", lc)
	if err != nil {
		t.Fatal(err)
	}
	defer cap.Close()

	lat, _ := s.Latency()
	t.Logf("low latency: buffer %d frames (%v), latency %v", s.BufferFrames(), s.Config().Buffer, lat)

	done := make(chan error, 1)
	go func() {
		data := tone(c, 1000, 600*time.Millisecond, 0.25)
		for len(data) > 0 {
			k := min(len(data), 64*c.FrameSize())

			if _, err := s.Write(data[:k]); err != nil {
				done <- err

				return
			}

			data = data[k:]
		}

		done <- s.Drain()
	}()

	buf := make([]byte, lc.Rate*lc.FrameSize()/2)
	if _, err := cap.Read(buf); err != nil {
		t.Fatal(err)
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	sineFit(t, f32Mono(buf, lc.Channels), 1000, float64(lc.Rate), 0.25)
}

func TestPositionWhileWriting(t *testing.T) {
	needDevice(t, Render)

	s, err := OpenPlayback("", Config{Rate: 48000, Channels: 2, Format: F32})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	done := make(chan error, 1)
	go func() {
		_, err := s.Write(tone(s.Config(), 440, time.Second, 0.05))
		done <- err
	}()

	var last uint64

	advances := 0

	for range 10 {
		time.Sleep(50 * time.Millisecond)

		start := time.Now()

		p, err := s.Position()
		if err != nil {
			t.Fatal(err)
		}

		if d := time.Since(start); d > 20*time.Millisecond {
			t.Errorf("Position blocked %v while Write runs", d)
		}

		if p > last {
			advances++
		}

		last = p
	}

	if err := <-done; err != nil {
		t.Fatal(err)
	}

	if advances < 8 {
		t.Errorf("position advanced %d times in 10 polls", advances)
	}
}

func TestStopDiscards(t *testing.T) {
	needDevice(t, Render)

	s, err := OpenPlayback("", Config{Rate: 48000, Channels: 2, Format: F32})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.Write(tone(s.Config(), 440, 10*time.Millisecond, 0.05)); err != nil {
		t.Fatal(err)
	}

	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}

	if pad, err := s.client.currentPadding(); err != nil || pad != 0 {
		t.Errorf("padding %d after Stop of an unstarted stream, %v", pad, err)
	}

	c := Config{Rate: 48000, Channels: 2, Format: S16, Exclusive: true}
	if ok, _ := IsSupported("", Render, c); !ok {
		return
	}

	x, err := OpenPlayback("", c)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()

	if _, err := x.Write(tone(c, 440, time.Millisecond, 0.05)); err != nil {
		t.Fatal(err)
	}

	if err := x.Stop(); err != nil {
		t.Fatal(err)
	}

	if len(x.xbuf) != 0 {
		t.Errorf("%d bytes kept after Stop in exclusive mode", len(x.xbuf))
	}
}
