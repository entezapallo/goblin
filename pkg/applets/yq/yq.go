// Package yq es el applet yq de grimoire: procesador de formatos
// autocontenido (yaml/json/toml/xml/csv/ini/hcl/…) sobre yqlib, pensado para
// parsear expresiones complejas dentro de los scripts .gsh. No es la CLI
// completa de mikefarah/yq: sin cobra ni completions de shell, y sin el
// formato lua (excluido del build con el tag yq_nolua).
//
// Uso: yq [flags] expresión [archivo...]
//
// Flags: -o/--output-format, -p/--input-format, -i/--in-place,
// -n/--null-input, --version, -h/--help. Sin archivos lee de stdin;
// sin expresión (un solo archivo) la expresión es ".".
package yq

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mikefarah/yq/v4/pkg/yqlib"

	"goblin/pkg/core"
)

const usage = "uso: yq [flags] expresión [archivo...]\n" +
	"  -o, --output-format formato   salida (default auto: por extensión; stdin yaml)\n" +
	"  -p, --input-format formato    entrada (default: por extensión; stdin yaml)\n" +
	"  -i, --in-place                escribir sobre el archivo de entrada (atómico)\n" +
	"  -n, --null-input              evaluar sobre un nodo nulo, sin leer entrada\n" +
	"      --version                 versión embebida\n"

type options struct {
	inFormat  string
	outFormat string
	inPlace   bool
	nullInput bool
}

// Run executes the yq command with the given arguments.
func Run(stdio *core.Stdio, args []string) int {
	opts, pos, code := parseArgs(stdio, args)
	if code >= 0 {
		return code
	}

	expr := "."
	var files []string
	switch {
	case opts.nullInput:
		if len(pos) > 0 {
			expr = pos[0]
		}
	case len(pos) == 0:
		files = []string{"-"}
	case len(pos) == 1 && isExistingFile(pos[0]):
		files = pos
	default:
		expr = pos[0]
		files = pos[1:]
		if len(files) == 0 {
			files = []string{"-"}
		}
	}

	if opts.nullInput {
		encoder, err := makeEncoder(resolveOutFormat(opts.outFormat, "-"))
		if err != nil {
			stdio.Errorf("yq: %v\n", err)
			return core.ExitFailure
		}
		printer := yqlib.NewPrinter(encoder, yqlib.NewSinglePrinterWriter(stdio.Out))
		if err := yqlib.NewStreamEvaluator().EvaluateNew(expr, printer); err != nil {
			stdio.Errorf("yq: %v\n", err)
			return core.ExitFailure
		}
		return core.ExitSuccess
	}

	yqlib.InitExpressionParser()
	node, err := yqlib.ExpressionParser.ParseExpression(expr)
	if err != nil {
		stdio.Errorf("yq: %v\n", err)
		return core.ExitFailure
	}

	for _, file := range files {
		if err := evalOne(stdio, opts, file, node); err != nil {
			stdio.Errorf("yq: %s: %v\n", file, err)
			return core.ExitFailure
		}
	}
	return core.ExitSuccess
}

// resolveOutFormat resuelve `auto` como upstream: el formato de salida sigue
// la extensión del archivo de entrada; stdin (y lo desconocido) es YAML.
func resolveOutFormat(name, filename string) string {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "auto", "a":
		return formatFromExtension(filename)
	}
	return name
}

func parseArgs(stdio *core.Stdio, args []string) (options, []string, int) {
	opts := options{outFormat: "auto"}
	var pos []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, bool) {
			if i+1 >= len(args) {
				return "", false
			}
			i++
			return args[i], true
		}
		switch {
		case arg == "--":
			pos = append(pos, args[i+1:]...)
			return opts, pos, -1
		case arg == "-h" || arg == "--help":
			fmt.Fprint(stdio.Out, usage)
			return opts, pos, core.ExitSuccess
		case arg == "--version" || arg == "-V":
			stdio.Println("yq version goblin (yqlib embebido, sin lua)")
			return opts, pos, core.ExitSuccess
		case arg == "-i" || arg == "--in-place":
			opts.inPlace = true
		case arg == "-n" || arg == "--null-input":
			opts.nullInput = true
		case arg == "-o" || arg == "--output-format":
			v, ok := next()
			if !ok {
				return opts, pos, core.UsageError(stdio, "yq", arg+" requiere un valor")
			}
			opts.outFormat = v
		case strings.HasPrefix(arg, "--output-format="):
			opts.outFormat = strings.TrimPrefix(arg, "--output-format=")
		case strings.HasPrefix(arg, "-o="):
			opts.outFormat = strings.TrimPrefix(arg, "-o=")
		case strings.HasPrefix(arg, "-o"):
			opts.outFormat = strings.TrimPrefix(arg, "-o")
		case arg == "-p" || arg == "--input-format":
			v, ok := next()
			if !ok {
				return opts, pos, core.UsageError(stdio, "yq", arg+" requiere un valor")
			}
			opts.inFormat = v
		case strings.HasPrefix(arg, "--input-format="):
			opts.inFormat = strings.TrimPrefix(arg, "--input-format=")
		case strings.HasPrefix(arg, "-p="):
			opts.inFormat = strings.TrimPrefix(arg, "-p=")
		case strings.HasPrefix(arg, "-p"):
			opts.inFormat = strings.TrimPrefix(arg, "-p")
		case strings.HasPrefix(arg, "-") && arg != "-" && !strings.HasPrefix(arg, "--"):
			// Grupo corto de booleanos (-in) o con valor pegado ya cubierto.
			bad := ""
			for _, c := range arg[1:] {
				switch c {
				case 'i':
					opts.inPlace = true
				case 'n':
					opts.nullInput = true
				default:
					bad = string(c)
				}
			}
			if bad != "" {
				return opts, pos, core.UsageError(stdio, "yq", "flag no soportado: -"+bad+"\n"+usage)
			}
		case strings.HasPrefix(arg, "--"):
			return opts, pos, core.UsageError(stdio, "yq", "flag no soportado: "+arg+"\n"+usage)
		default:
			pos = append(pos, arg)
		}
	}
	if opts.inPlace && opts.nullInput {
		return opts, pos, core.UsageError(stdio, "yq", "-i y -n son incompatibles")
	}
	return opts, pos, -1
}

func isExistingFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func isLuaFormat(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == "lua" || n == "l"
}

func makeEncoder(formatName string) (yqlib.Encoder, error) {
	if isLuaFormat(formatName) {
		return nil, fmt.Errorf("formato lua excluido del build (tag yq_nolua)")
	}
	format, err := yqlib.FormatFromString(formatName)
	if err != nil {
		return nil, err
	}
	// La salida de un applet va a pipes y archivos de otros procesos: nada
	// de color, como hace el CLI upstream cuando no hay TTY.
	yqlib.ConfiguredYamlPreferences.ColorsEnabled = false
	yqlib.ConfiguredJSONPreferences.ColorsEnabled = false
	yqlib.ConfiguredKYamlPreferences.ColorsEnabled = false
	yqlib.ConfiguredHclPreferences.ColorsEnabled = false
	yqlib.ConfiguredTomlPreferences.ColorsEnabled = false
	encoder := format.EncoderFactory()
	if encoder == nil {
		return nil, fmt.Errorf("formato de salida no soportado: %s", formatName)
	}
	return encoder, nil
}

func makeDecoder(opts options, filename string) (yqlib.Decoder, error) {
	name := opts.inFormat
	if name == "" {
		name = formatFromExtension(filename)
	}
	if isLuaFormat(name) {
		return nil, fmt.Errorf("formato lua excluido del build (tag yq_nolua)")
	}
	format, err := yqlib.FormatFromString(name)
	if err != nil {
		return nil, err
	}
	if format.DecoderFactory == nil {
		return nil, fmt.Errorf("formato de entrada no soportado: %s", name)
	}
	decoder := format.DecoderFactory()
	if decoder == nil {
		return nil, fmt.Errorf("formato de entrada no soportado: %s", name)
	}
	return decoder, nil
}

func formatFromExtension(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".json":
		return "json"
	case ".toml":
		return "toml"
	case ".xml":
		return "xml"
	case ".csv":
		return "csv"
	case ".tsv":
		return "tsv"
	case ".ini":
		return "ini"
	case ".props", ".properties":
		return "props"
	case ".tf", ".hcl":
		return "hcl"
	default:
		return "yaml"
	}
}

func evalOne(stdio *core.Stdio, opts options, filename string, node *yqlib.ExpressionNode) (err error) {
	decoder, err := makeDecoder(opts, filename)
	if err != nil {
		return err
	}
	encoder, err := makeEncoder(resolveOutFormat(opts.outFormat, filename))
	if err != nil {
		return err
	}

	var out io.Writer = stdio.Out
	if opts.inPlace {
		if filename == "-" {
			return fmt.Errorf("-i requiere un archivo, no stdin")
		}
		// Mismo handler que el CLI upstream: escribe a un temporal y
		// renombra al final, preservando modo y symlinks.
		handler := yqlib.NewWriteInPlaceHandler(filename)
		tmp, err := handler.CreateTempFile()
		if err != nil {
			return err
		}
		out = tmp
		ok := false
		defer func() {
			if ferr := handler.FinishWriteInPlace(ok); err == nil {
				err = ferr
			}
		}()
		defer func() { ok = err == nil }()
	}

	var reader io.Reader
	if filename == "-" {
		reader = stdio.In
	} else {
		f, err := os.Open(filename) // #nosec G204 -- ruta escrita en el script .gsh
		if err != nil {
			return err
		}
		defer f.Close()
		reader = f
	}

	printer := yqlib.NewPrinter(encoder, yqlib.NewSinglePrinterWriter(out))
	_, err = yqlib.NewStreamEvaluator().Evaluate(filename, reader, node, printer, decoder)
	return err
}
