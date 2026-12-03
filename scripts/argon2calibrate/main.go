// Command argon2calibrate measures what the product's Argon2id password hash costs on the machine it runs on and
// says which number of passes (t) meets the DEC-006 target of about 250 to 500 ms per hash on the minimum supported
// hardware (one vCPU, 1 GB RAM). It uses the memory, lanes and key length of service.DefaultArgon2Params, so it stays
// in step with the product, and varies only t. See docs/dev/argon2-benchmark.md.
//
//	argon2calibrate                  # t from 2 to 10, 5 runs each
//	argon2calibrate -runs 9 -tmax 12
//
// Build a copy for a server without Go:
//
//	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o argon2calibrate ./scripts/argon2calibrate
//
// It also times two hashes at once at the recommended t, the most the product admits in parallel
// (internal/passwordwork). The output is plain text for pasting into the benchmark record.
package main

import (
	"bufio"
	"crypto/rand"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/djshellshoxxx/circula/internal/passwordwork"
	"github.com/djshellshoxxx/circula/internal/service"
)

// Target band and floor (DEC-006, decided 2026-12-03).
const (
	targetLow  = 250 * time.Millisecond
	targetHigh = 500 * time.Millisecond
	// minPasses keeps any recommendation at or above the OWASP minimum work (19 MiB, t=2); at 64 MiB t=2 is
	// already well above it.
	minPasses = 2
)

type result struct {
	passes uint32
	median time.Duration
	min    time.Duration
	max    time.Duration
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "argon2calibrate:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("argon2calibrate", flag.ContinueOnError)
	runs := fs.Int("runs", 5, "hashes per value of t (the median is used)")
	tmin := fs.Uint("tmin", minPasses, "smallest t to measure")
	tmax := fs.Uint("tmax", 10, "largest t to measure")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *runs < 1 || *runs > 101 {
		return fmt.Errorf("-runs must be between 1 and 101")
	}
	if *tmin < minPasses || *tmax < *tmin || *tmax > 16 {
		return fmt.Errorf("need %d <= -tmin <= -tmax <= 16", minPasses)
	}
	def := service.DefaultArgon2Params()
	fmt.Fprintf(out, "machine: %s, %d CPU(s), GOMAXPROCS=%d, %s RAM, %s/%s\n",
		cpuModel(), runtime.NumCPU(), runtime.GOMAXPROCS(0), memTotal(), runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(out, "product default: m=%d KiB, t=%d, p=%d; admission limit %d hashes at once\n",
		def.MemoryKiB, def.Time, def.Threads, passwordwork.DefaultLimit)
	fmt.Fprintf(out, "target: %v to %v per hash\n\n", targetLow, targetHigh)
	fmt.Fprintf(out, "%4s  %10s  %10s  %10s\n", "t", "median", "min", "max")

	var results []result
	for t := uint32(*tmin); t <= uint32(*tmax); t++ { //nolint:gosec // bounded to 16 above
		r := measure(t, def, *runs)
		results = append(results, r)
		fmt.Fprintf(out, "%4d  %10s  %10s  %10s\n", r.passes, ms(r.median), ms(r.min), ms(r.max))
		if r.median > 2*targetHigh { // larger t only gets slower
			break
		}
	}
	rec, why := recommend(results, def.Time)
	fmt.Fprintf(out, "\nrecommendation: t=%d (%s)\n", rec, why)
	if rec != 0 {
		pair := measurePair(rec, def)
		fmt.Fprintf(out, "two hashes at once at t=%d: %s wall time\n", rec, ms(pair))
	}
	return nil
}

// recommend applies the DEC-006 rule: keep the current t when its median is inside the band; otherwise pick the
// smallest measured t whose median is inside it. When none is inside, pick the largest t at or below the upper bound
// (a slow machine) or the smallest t at or above the lower bound (a fast one). It returns 0 when nothing was measured.
func recommend(results []result, current uint32) (uint32, string) {
	if len(results) == 0 {
		return 0, "nothing measured"
	}
	in := func(d time.Duration) bool { return d >= targetLow && d <= targetHigh }
	for _, r := range results {
		if r.passes == current && in(r.median) {
			return current, "current default is inside the target: keep it"
		}
	}
	for _, r := range results {
		if in(r.median) {
			return r.passes, "smallest t inside the target"
		}
	}
	if results[0].median > targetHigh {
		return results[0].passes, "every measured t is above the target: this machine is slower than the minimum; use the smallest t measured and check the hardware"
	}
	var best uint32
	for _, r := range results {
		if r.median <= targetHigh {
			best = r.passes
		}
	}
	return best, "no t lands inside the target: largest t at or below the upper bound"
}

func measure(t uint32, p service.Argon2Params, runs int) result {
	pw, salt := []byte("calibration password Zq81canary"), make([]byte, p.SaltLen)
	_, _ = rand.Read(salt)
	times := make([]time.Duration, 0, runs)
	for range runs {
		start := time.Now()
		_ = argon2.IDKey(pw, salt, t, p.MemoryKiB, p.Threads, p.KeyLen)
		times = append(times, time.Since(start))
	}
	slices.Sort(times)
	return result{passes: t, median: times[len(times)/2], min: times[0], max: times[len(times)-1]}
}

// measurePair times passwordwork.DefaultLimit hashes started together: the slowest sign-in when the admission limit
// is full.
func measurePair(t uint32, p service.Argon2Params) time.Duration {
	pw, salt := []byte("calibration password Zq81canary"), make([]byte, p.SaltLen)
	_, _ = rand.Read(salt)
	var wg sync.WaitGroup
	start := time.Now()
	for range passwordwork.DefaultLimit {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = argon2.IDKey(pw, salt, t, p.MemoryKiB, p.Threads, p.KeyLen)
		}()
	}
	wg.Wait()
	return time.Since(start)
}

func ms(d time.Duration) string { return fmt.Sprintf("%.0f ms", float64(d)/float64(time.Millisecond)) }

// cpuModel and memTotal are best effort (Linux /proc); they only label the output.
func cpuModel() string {
	if v := procField("/proc/cpuinfo", "model name"); v != "" {
		return v
	}
	return "unknown CPU"
}

func memTotal() string {
	if v := procField("/proc/meminfo", "MemTotal"); v != "" {
		return v
	}
	return "unknown"
}

func procField(path, key string) string {
	f, err := os.Open(path) //nolint:gosec // fixed /proc paths
	if err != nil {
		return ""
	}
	defer f.Close() //nolint:errcheck // read-only
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
