// Command vocoder-speed measures how fast this computer runs the software
// vocoder: in this program, as the server may do it one day, and in md380-emu
// under qemu, as it does now. It also checks that both give the same.
//
// It is not part of the packages. To make one for a Raspberry Pi:
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./cmd/vocoder-speed
package main

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/ambe-server/internal/ambe2"
	"github.com/w1jar/ambe-server/internal/md380"
	"github.com/w1jar/ambe-server/internal/softchip"
)

const (
	frames = 500 // 10 s of voice
	frame  = 20 * time.Millisecond
)

func main() {
	log.SetFlags(0)
	dir := md380.Dir
	if len(os.Args) > 1 {
		if os.Args[1] == "vocoder" { // md380.Dial starts this program so
			if len(os.Args) == 4 {
				dir = os.Args[3]
			}
			if err := md380.Relay(dir, os.Stdin, os.Stdout); err != nil {
				log.Fatal(err)
			}
			return
		}
		dir = os.Args[1]
	}
	if err := run(dir); err != nil {
		log.Fatal("vocoder-speed: ", err)
	}
}

func run(dir string) error {
	fmt.Printf("%s, %s, %d cores\n\n", model(), runtime.GOARCH, runtime.NumCPU())
	fw, err := md380.LoadFirmware(filepath.Join(dir, "md380-emu"))
	if err != nil {
		return fmt.Errorf("%w\nThis needs the package md380-emu. If it is not in %s, give its directory: vocoder-speed DIR", err, md380.Dir)
	}
	voice := speech()

	codec := fw.NewCodec()
	ours, err := measure(codec, voice)
	if err != nil {
		return err
	}
	fmt.Println("Time for a voice frame of 20 ms, in ms:")
	fmt.Println()
	fmt.Println("                 encode          decode")
	fmt.Println("              middle  worst   middle  worst   both")
	ours.print("built in")

	if emu, err := md380.Dial(dir); err != nil {
		fmt.Printf("qemu:         does not run: %v\n", err)
	} else {
		defer emu.Close()
		theirs, err := measure(emu, voice)
		if err != nil {
			return err
		}
		theirs.print("qemu")
		same := 0
		for i := range voice {
			if ours.coded[i] == theirs.coded[i] {
				same++
			}
		}
		fmt.Printf("\nCoded the same by both: %d of %d frames\n", same, frames)
	}

	// All cores at once is slower for each: less memory bandwidth, and heat.
	var wg sync.WaitGroup
	all := make([]result, runtime.NumCPU())
	errs := make([]error, len(all))
	for i := range all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			all[i], errs[i] = measure(fw.NewCodec(), voice)
		}()
	}
	wg.Wait()
	slowest := time.Duration(0)
	for i, r := range all {
		if errs[i] != nil {
			return errs[i]
		}
		slowest = max(slowest, r.both())
	}
	fmt.Printf("\nBuilt in, %d vocoders at once: %.1f ms for both, %.0f%% of a core each\n",
		len(all), ms(slowest), 100*float64(slowest)/float64(frame))
	return nil
}

type vocoder interface {
	Encode(*softchip.PCM) (ambe2.Frame, error)
	Decode(ambe2.Frame) (*softchip.PCM, error)
}

type result struct {
	encode, decode []time.Duration // in order of size
	coded          []ambe2.Frame
}

func measure(v vocoder, voice []*softchip.PCM) (r result, err error) {
	for i, pcm := range voice {
		start := time.Now()
		f, err := v.Encode(pcm)
		if err != nil {
			return r, err
		}
		middle := time.Now()
		if _, err := v.Decode(f); err != nil {
			return r, err
		}
		end := time.Now()
		r.coded = append(r.coded, f)
		if i >= 25 { // at first, the program is translated
			r.encode, r.decode = append(r.encode, middle.Sub(start)), append(r.decode, end.Sub(middle))
		}
	}
	slices.Sort(r.encode)
	slices.Sort(r.decode)
	return r, nil
}

func (r result) both() time.Duration { return r.encode[len(r.encode)/2] + r.decode[len(r.decode)/2] }

func (r result) print(name string) {
	n := len(r.encode)
	fmt.Printf("%-12s %7.2f %6.2f  %7.2f %6.2f  %5.1f\n", name,
		ms(r.encode[n/2]), ms(r.encode[n-1]), ms(r.decode[n/2]), ms(r.decode[n-1]), ms(r.both()))
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// speech is something like it: a voice that goes up and down, through
// changing resonances, in words.
func speech() []*softchip.PCM {
	voice := make([]*softchip.PCM, frames)
	phase := 0.0
	for n := range voice {
		voice[n] = new(softchip.PCM)
		for i := range voice[n] {
			t := float64(n*softchip.Samples+i) / 8000
			hz := 130 + 30*math.Sin(2*math.Pi*0.7*t)
			phase += 2 * math.Pi * hz / 8000
			first, second := 500+200*math.Sin(2*math.Pi*1.3*t), 1500+500*math.Sin(2*math.Pi*0.9*t)
			v := 0.0
			for k := 1.0; k*hz < 3600; k++ {
				v += math.Sin(k*phase) * (0.05 + math.Exp(-math.Abs(k*hz-first)/150) + math.Exp(-math.Abs(k*hz-second)/200)/2)
			}
			word := max(0, math.Sin(2*math.Pi*1.1*t)+0.5)
			voice[n][i] = int16(min(max(4000*v*word, math.MinInt16), math.MaxInt16))
		}
	}
	return voice
}

func model() string {
	if b, err := os.ReadFile("/proc/device-tree/model"); err == nil {
		return strings.TrimRight(string(b), "\x00")
	}
	b, _ := os.ReadFile("/proc/cpuinfo")
	for line := range strings.Lines(string(b)) {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) == "model name" {
			return strings.TrimSpace(value)
		}
	}
	return "unknown computer"
}
