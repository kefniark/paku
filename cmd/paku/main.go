// Command paku encodes WAV files into Paku packets for offline game builds.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kefniark/paku"
	"github.com/kefniark/paku/cmd/paku/wav"
)

const usage = `Usage: paku encode <file.wav | directory | -> [--output path] [--force]

Encode mono or stereo 16-, 24- or 32-bit integer PCM WAVs.
Each .paku file goes beside its source by default. Directories are
scanned recursively and keep their folder structure.

  -o, --output PATH   Write to a .paku file, a directory or - for stdout
      --force         Replace existing .paku files
  -h, --help          Show this help

Options can go before or after the input. Use -- before a name starting
with a dash. End a new directory path with a slash.

Examples:
  paku encode click.wav
  paku encode click.wav -o assets/click.paku
  paku encode sounds/ --output assets/
  ffmpeg -i music.flac -f wav -c:a pcm_s16le - | paku encode - -o music.paku

Use - for one WAV on stdin. Without -o, stdin produces binary stdout.
The encoder buffers one whole clip, so use a finite input.
`

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "paku:", err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errUsage = errors.New("try 'paku encode --help' for examples")

type options struct {
	input, output string
	force, help   bool
}

func parse(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return o, errors.New("usage: paku encode <file.wav | directory | -> [--output path] [--force]")
	}
	switch args[0] {
	case "help", "-h", "--help":
		o.help = true
		return o, nil
	case "encode":
	default:
		return o, fmt.Errorf("unknown command %q", args[0])
	}
	positional := false
	for i := 1; i < len(args); i++ {
		arg := args[i]
		if arg == "" {
			return o, errors.New("empty input path")
		}
		if !positional && strings.HasPrefix(arg, "-") && arg != "-" {
			key, value, hasValue := strings.Cut(arg, "=")
			switch key {
			case "--":
				positional = true
			case "-h", "--help":
				o.help = true
				return o, nil
			case "--force", "-force":
				o.force = true
			case "-o", "--output", "-output":
				if o.output != "" {
					return o, errors.New("specify --output only once")
				}
				if !hasValue && i+1 < len(args) {
					i++
					value = args[i]
					if strings.HasPrefix(value, "-") && value != "-" {
						value = ""
					}
				}
				if value == "" {
					return o, fmt.Errorf("%s needs a path or - for stdout", key)
				}
				o.output = value
				continue
			default:
				return o, fmt.Errorf("unknown option %q", arg)
			}
			if hasValue {
				return o, fmt.Errorf("%s does not take a value", key)
			}
			continue
		}
		if o.input != "" {
			return o, fmt.Errorf("unexpected argument %q, use a directory to encode multiple files", arg)
		}
		o.input = arg
	}
	if o.input == "" {
		return o, errors.New("missing input, specify a WAV file, directory or - for stdin")
	}
	if o.force && (o.output == "-" || o.input == "-" && o.output == "") {
		return o, errors.New("--force requires a file destination")
	}
	return o, nil
}

func run(args []string, in io.Reader, out io.Writer) error {
	o, err := parse(args)
	if err != nil {
		return fmt.Errorf("%v\n%w", err, errUsage)
	}
	if o.help {
		_, err := io.WriteString(out, usage)
		return err
	}
	if o.input == "-" && o.output == "" {
		if f, ok := out.(*os.File); ok && isDevice(f) {
			return errors.New("refusing to send binary audio to a device, use -o sound.paku or redirect stdout")
		}
		o.output = "-"
	}
	files, dir, err := plan(o.input, o.output)
	if err != nil {
		return err
	}
	if o.output == "-" {
		packet, _, err := compress(o.input, in)
		if err != nil {
			return err
		}
		n, err := out.Write(packet)
		if err == nil && n != len(packet) {
			err = io.ErrShortWrite
		}
		if err != nil {
			return fmt.Errorf("writing stdout: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("creating output directory: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	for _, f := range files {
		if err := checkOutput(root, f.dst, o.force); err != nil {
			return err
		}
	}
	for _, f := range files {
		packet, format, err := compress(f.src, in)
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, f.dst)
		if err := save(root, f.dst, packet, o.force); err != nil {
			return fmt.Errorf("writing %s: %w", dst, err)
		}
		layout := "mono"
		if format.Channels == 2 {
			layout = "stereo"
		}
		if _, err := fmt.Fprintf(out, "%s -> %s (%s, %d Hz, %d bytes)\n", f.src, dst, layout, format.Rate, len(packet)); err != nil {
			return fmt.Errorf("reporting completed output %s: %w", dst, err)
		}
	}
	return nil
}

// Avoid sending binary audio to a console. Keep redirection to the null
// device available for scripts that discard the result.
func isDevice(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

func compress(src string, in io.Reader) ([]byte, wav.Format, error) {
	size := int64(-1)
	if src == "-" {
		src = "stdin"
	} else {
		f, err := os.Open(src)
		if err != nil {
			return nil, wav.Format{}, err
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil {
			return nil, wav.Format{}, err
		}
		in, size = f, info.Size()
	}
	format, pcm, err := wav.Read(in, size)
	if err != nil {
		return nil, format, fmt.Errorf("%s: %w", src, err)
	}
	encode := paku.Encode
	if format.Channels == 2 {
		encode = paku.EncodeStereo
	}
	packet, err := encode(pcm, format.Rate)
	if err != nil {
		return nil, format, fmt.Errorf("encoding %s: %w", src, err)
	}
	return packet, format, nil
}
