// ig-37-cal: calibrates the stereo section of a Heathkit IG-37 FM stereo
// generator. It measures the stereo composite and shows, live in a browser,
// what each alignment adjustment is doing.
//
//	ig-37-cal [live] [flags]     live view (default)
//	ig-37-cal fit FILE.csv...    readouts from Siglent captures
//	ig-37-cal diagnose FILE...   alignment plan from captures
//	ig-37-cal decode FILE.csv... stereo WAV + spectra from captures
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"time"

	"github.com/JaimeMaertz/ig-37-cal/internal/live"
	"github.com/JaimeMaertz/ig-37-cal/internal/mpx"
	"github.com/JaimeMaertz/ig-37-cal/internal/source"
	"github.com/JaimeMaertz/ig-37-cal/internal/web"
)

func main() {
	args := os.Args[1:]
	cmd := "live"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "live":
		err = runLive(args)
	case "fit":
		err = runFit(args)
	case "diagnose":
		err = runDiagnose(args)
	case "decode":
		err = runDecode(args)
	default:
		err = fmt.Errorf("unknown command %q (live, fit, diagnose, decode)", cmd)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func runLive(args []string) error {
	fl := flag.NewFlagSet("live", flag.ExitOnError)
	src := fl.String("src", "rtl", "rtl | sim | simrf | csv:FILE[,FILE...]")
	freq := fl.Float64("freq", 100.0, "IG-37 RF frequency, MHz (rtl)")
	gain := fl.String("gain", "auto", "tuner gain in dB, or auto (rtl)")
	dev := fl.Int("device", 0, "RTL-SDR device index")
	addr := fl.String("addr", "localhost:8037", "web UI address")
	avg := fl.Float64("avg", 0.5, "averaging time constant, s")
	ppm := fl.Float64("ppm", 0, "source clock error, ppm (corrects frequency readouts)")
	dwell := fl.Duration("dwell", 4*time.Second, "csv: time on each file before the next")
	open := fl.Bool("open", true, "open the browser")
	fl.Parse(args)

	var s source.Source
	switch {
	case *src == "rtl":
		auto := *gain == "auto"
		var g float64
		if !auto {
			if _, err := fmt.Sscan(*gain, &g); err != nil {
				return fmt.Errorf("-gain: %v", err)
			}
		}
		r, err := source.NewRTL(*dev, *freq*1e6, g, auto)
		if err != nil {
			return err
		}
		defer r.Close()
		s = r
	case *src == "sim":
		s = source.NewSim(mpx.DefaultSim(), false)
	case *src == "simrf":
		s = source.NewSim(mpx.DefaultSim(), true)
	case strings.HasPrefix(*src, "csv:"):
		log.Printf("loading and decimating captures...")
		r, err := source.NewReplay(strings.Split(strings.TrimPrefix(*src, "csv:"), ","), *dwell)
		if err != nil {
			return err
		}
		s = r
	default:
		return fmt.Errorf("-src %q: want rtl, sim, simrf or csv:FILE", *src)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a := live.New(s, *avg, *ppm)
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	url := "http://" + ln.Addr().String() + "/"
	log.Printf("%s → %s (Ctrl+C to stop)", s.Status().Label, url)
	srv := &http.Server{Handler: web.New(a).Handler()}
	go srv.Serve(ln)
	if *open {
		openBrowser(url)
	}
	err = a.Run(ctx)
	shut, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	srv.Shutdown(shut)
	return err
}

func openBrowser(url string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		c = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		c = exec.Command("open", url)
	default:
		c = exec.Command("xdg-open", url)
	}
	c.Start()
}
