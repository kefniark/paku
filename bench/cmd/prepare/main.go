package main

import (
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/kefniark/paku/bench/internal/suite"
)

func main() {
	input := flag.String("input", "", "QOA test ZIP or folder containing source WAVs")
	manifest := flag.String("suite", "suite.csv", "category,path CSV, or empty for a directory organized by category")
	dir := flag.String("out", "", "new directory for encoded benchmark material")
	ms := flag.Int("ms", 1000, "maximum excerpt duration in ms (0 for full files)")
	jobs := flag.Int("jobs", min(8, runtime.GOMAXPROCS(0)), "offline encoding workers")
	flag.Parse()
	if *input == "" || *dir == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := suite.Prepare(*input, *manifest, *dir, *ms, *jobs); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
