// Command vocoder-bench measures how many simultaneous real-time voice
// streams the software AMBE vocoder (UDP 127.0.0.1:2470 by default) can
// serve, for example on a Raspberry Pi. It is a developer tool and is not
// part of the package.
//
// Every simulated stream has its own vocoder client, as separate modes and
// the hat leveler have in the node, and sends one request every 20 ms
// (50 frames/s) in real time. A request that finishes late makes the stream
// skip the slots it missed instead of catching up, like a live stream. For
// each pattern (encode, decode, mixed) it runs 1..-max streams for -dur
// seconds each, after a 2 s warm-up that is left out of the statistics, and
// prints one row per step: request rate, latency median/p95/p99/max,
// requests over 20 ms, timeouts and errors, the share of frames that met the
// 20 ms budget, the CPU use of the vocoder process and the 1-minute load.
//
// Usage:
//
//	vocoder-bench [-addr 127.0.0.1:2470] [-max 4] [-dur 20] \
//	    [-patterns encode,decode,mixed] [-timeout 60ms] [-pid N]
//
// Encode streams send speech clips, decode streams send frames made by
// encoding the same clips once at startup. The vocoder's CPU use is read from
// /proc for the process that owns the UDP port (or -pid); where that is not
// possible (another user's process, not Linux) the column shows n/a. The
// exit status is 1 if the vocoder does not answer a preflight check.
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

const (
	period = 20 * time.Millisecond // one frame
	budget = period                // a frame meets real time within this
	warmup = 2 * time.Second
)

// sample is one stream's result for the measured window.
type sample struct {
	lat      []time.Duration // answered requests
	timeouts int
	errs     int
	missed   int // slots skipped because the previous request was late
}

// row is the summary of one step.
type row struct {
	requests          int
	reqPerSec         float64
	med, p95, p99, mx time.Duration
	over              int
	timeouts, errs    int
	metPct            float64
}

func main() {
	addr := flag.String("addr", "127.0.0.1:2470", "vocoder address")
	maxN := flag.Int("max", 4, "largest number of simultaneous streams")
	dur := flag.Int("dur", 20, "seconds per step (after a 2 s warm-up)")
	pats := flag.String("patterns", "encode,decode,mixed", "comma list of encode, decode, mixed")
	timeout := flag.Duration("timeout", vocoder.DefaultTimeout, "per-request timeout")
	pid := flag.Int("pid", 0, "vocoder process id (default: the owner of the UDP port)")
	flag.Parse()

	var patterns []string
	for _, p := range strings.Split(*pats, ",") {
		p = strings.TrimSpace(p)
		switch p {
		case "":
		case "encode", "decode", "mixed":
			patterns = append(patterns, p)
		default:
			fatalf("unknown pattern %q (use encode, decode, mixed)", p)
		}
	}
	if len(patterns) == 0 || *maxN < 1 || *dur < 1 {
		fatalf("need at least one pattern, -max >= 1 and -dur >= 1")
	}

	pcm := speech()
	ambe, err := preflight(*addr, *timeout, pcm)
	if err != nil {
		fatalf("no answer from the vocoder at %s: is it installed and running? (%v)", *addr, err)
	}
	if *pid == 0 {
		*pid = pidOfUDP(*addr)
	}

	fmt.Printf("board: %s\ncpu:   %s\nvocoder pid: %s, load at start: %s\n", boardModel(), cpuModel(), pidStr(*pid), load())
	fmt.Printf("frames: %d speech, %d AMBE; timeout %s; %d s per step after %s warm-up\n\n", len(pcm), len(ambe), *timeout, *dur, warmup)
	fmt.Printf("%-7s %2s %7s %7s %7s %7s %7s %6s %7s %7s %7s %6s\n",
		"pattern", "N", "req/s", "med ms", "p95 ms", "p99 ms", "max ms", ">20ms", "tmo/err", "met %", "cpu %", "load")

	verdict := map[string]int{}
	for _, p := range patterns {
		verdict[p] = 0
		for n := 1; n <= *maxN; n++ {
			r, cpu := runStep(*addr, *timeout, p, n, warmup, time.Duration(*dur)*time.Second, pcm, ambe, *pid)
			fmt.Printf("%-7s %2d %7.1f %7.2f %7.2f %7.2f %7.2f %6d %7s %7.1f %7s %6s\n",
				p, n, r.reqPerSec, ms(r.med), ms(r.p95), ms(r.p99), ms(r.mx), r.over,
				fmt.Sprintf("%d/%d", r.timeouts, r.errs), r.metPct, cpu, load())
			if r.ok() {
				verdict[p] = n
			} else {
				break
			}
		}
	}
	fmt.Println()
	for _, p := range patterns {
		if verdict[p] == 0 {
			fmt.Printf("verdict %-7s: not even 1 stream met the budget (>=99%% of frames within 20 ms, p99 < 20 ms)\n", p)
		} else {
			fmt.Printf("verdict %-7s: %d stream(s) (largest N with >=99%% of frames within 20 ms and p99 < 20 ms)\n", p, verdict[p])
		}
	}
}

func fatalf(f string, a ...any) {
	fmt.Fprintf(os.Stderr, "vocoder-bench: "+f+"\n", a...)
	os.Exit(1)
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// ok reports whether a step passes: at least 99% of frames within budget
// and a p99 under the budget.
func (r row) ok() bool { return r.requests > 0 && r.metPct >= 99 && r.p99 < budget }

// speech returns speech-like PCM frames: the built-in mode-name clips, or a
// synthesized voiced signal if they are missing.
func speech() [][vocoder.PCMSamples]int16 {
	prompts.Dir = "" // built-in clips only
	var out [][vocoder.PCMSamples]int16
	for _, m := range []string{"bm", "dmr", "ysf", "parrot"} {
		for _, f := range prompts.Frames(m) {
			out = append(out, [vocoder.PCMSamples]int16(f))
		}
	}
	if len(out) == 0 {
		out = synth(150)
	}
	return out
}

// synth makes n frames of a voiced signal: harmonics of a gliding pitch
// under a syllable-rate amplitude envelope.
func synth(n int) [][vocoder.PCMSamples]int16 {
	out := make([][vocoder.PCMSamples]int16, n)
	phase := 0.0
	for i := 0; i < n*vocoder.PCMSamples; i++ {
		t := float64(i) / 8000
		f0 := 110 + 30*math.Sin(2*math.Pi*0.7*t)
		phase += 2 * math.Pi * f0 / 8000
		env := 0.55 + 0.45*math.Sin(2*math.Pi*3.5*t)
		v := 0.0
		for h := 1; h <= 12; h++ {
			v += math.Sin(float64(h)*phase) / float64(h)
		}
		out[i/vocoder.PCMSamples][i%vocoder.PCMSamples] = int16(6000 * env * v)
	}
	return out
}

// preflight encodes the speech once (up to 150 frames) and returns the AMBE
// frames for the decode streams; it fails if the vocoder never answers.
func preflight(addr string, timeout time.Duration, pcm [][vocoder.PCMSamples]int16) ([][vocoder.AMBEBytes]byte, error) {
	c := vocoder.NewMD380(addr, timeout)
	defer c.Close()
	ctx := context.Background()
	answered := false
	var out [][vocoder.AMBEBytes]byte
	for i := 0; i < len(pcm) && i < 150; i++ {
		before := c.Stats().Timeouts
		f, err := c.Encode(ctx, &pcm[i])
		if err != nil || c.Stats().Timeouts != before {
			if !answered && i >= 2 {
				if err == nil {
					err = fmt.Errorf("timeout")
				}
				return nil, err
			}
			continue
		}
		answered = true
		out = append(out, f)
	}
	if !answered {
		return nil, fmt.Errorf("timeout")
	}
	if len(out) == 0 {
		out = [][vocoder.AMBEBytes]byte{vocoder.SilenceAMBE}
	}
	return out, nil
}

// pace calls fn once per slot of length period until ctx ends, in real time.
// missed is the number of slots skipped just before this call because the
// previous fn ran past them: a late stream does not catch up.
func pace(ctx context.Context, period time.Duration, fn func(slot, missed int)) {
	start := time.Now()
	slot, missed := 0, 0
	for {
		wait := time.Until(start.Add(time.Duration(slot) * period))
		if wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
		}
		if ctx.Err() != nil {
			return
		}
		fn(slot, missed)
		next := int(time.Since(start)/period) + 1
		missed = next - slot - 1
		slot = next
	}
}

// percentile is the nearest-rank percentile (0..100) of sorted d.
func percentile(d []time.Duration, p float64) time.Duration {
	if len(d) == 0 {
		return 0
	}
	i := int(math.Ceil(p/100*float64(len(d)))) - 1
	if i < 0 {
		i = 0
	}
	if i >= len(d) {
		i = len(d) - 1
	}
	return d[i]
}

// summarize merges the streams' samples measured over window.
func summarize(ss []sample, window time.Duration) row {
	var all []time.Duration
	var r row
	missed := 0
	for _, s := range ss {
		all = append(all, s.lat...)
		r.timeouts += s.timeouts
		r.errs += s.errs
		missed += s.missed
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	met := 0
	for _, l := range all {
		if l <= budget {
			met++
		}
	}
	r.over = len(all) - met
	r.requests = len(all) + r.timeouts + r.errs
	if total := r.requests + missed; total > 0 {
		r.metPct = 100 * float64(met) / float64(total)
	}
	r.reqPerSec = float64(len(all)) / window.Seconds()
	r.med, r.p95, r.p99 = percentile(all, 50), percentile(all, 95), percentile(all, 99)
	if len(all) > 0 {
		r.mx = all[len(all)-1]
	}
	return r
}

// runStep runs n streams of a pattern for warm+dur and returns the summary
// of the last dur and the vocoder's CPU use over it.
func runStep(addr string, timeout time.Duration, pattern string, n int, warm, dur time.Duration,
	pcm [][vocoder.PCMSamples]int16, ambe [][vocoder.AMBEBytes]byte, pid int) (row, string) {
	ctx, cancel := context.WithTimeout(context.Background(), warm+dur)
	defer cancel()
	measureFrom := time.Now().Add(warm)
	res := make([]sample, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		encode := pattern == "encode" || (pattern == "mixed" && i%2 == 0)
		wg.Add(1)
		go func(i int, encode bool) {
			defer wg.Done()
			res[i] = stream(ctx, addr, timeout, encode, i*37, pcm, ambe, measureFrom)
		}(i, encode)
	}
	cpuStart := startCPU(pid, measureFrom)
	wg.Wait()
	cpu := cpuStart()
	return summarize(res, dur), cpu
}

// stream is one paced stream with its own client. Requests that started
// before measureFrom, or were cut off by the end of the step, are dropped.
func stream(ctx context.Context, addr string, timeout time.Duration, encode bool, off int,
	pcm [][vocoder.PCMSamples]int16, ambe [][vocoder.AMBEBytes]byte, measureFrom time.Time) sample {
	c := vocoder.NewMD380(addr, timeout)
	defer c.Close()
	var s sample
	pace(ctx, period, func(slot, missed int) {
		t0 := time.Now()
		before := c.Stats().Timeouts
		var err error
		if encode {
			_, err = c.Encode(ctx, &pcm[(off+slot)%len(pcm)])
		} else {
			_, err = c.Decode(ctx, ambe[(off+slot)%len(ambe)])
		}
		lat := time.Since(t0)
		// The read deadline is the step's end when that comes first, so a
		// request cut off by it can fire before ctx reports done.
		if end, ok := ctx.Deadline(); t0.Before(measureFrom) || ctx.Err() != nil || (ok && !t0.Add(lat).Before(end)) {
			return
		}
		s.missed += missed
		switch {
		case c.Stats().Timeouts != before:
			s.timeouts++
		case err != nil:
			s.errs++
		default:
			s.lat = append(s.lat, lat)
		}
	})
	return s
}
