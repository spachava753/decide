package cli

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spachava753/gai"
	"github.com/spachava753/gai/x/classifier"
	"github.com/spf13/pflag"
)

const (
	defaultTimeout    = 30 * time.Second
	maxBatchLineBytes = 10 << 20 // 10 MiB per line in --lines / --ndjson mode
)

// CommonOpts holds flags shared across every decision subcommand.
type CommonOpts struct {
	Use             string
	Config          string
	Provider        string
	Model           string
	BaseURL         string
	Timeout         string
	SafetyID        string
	Headers         []string
	JSON            bool
	Input           string
	InputSet        bool
	File            string
	JSONInput       bool
	Media           []string
	Lines           bool
	NDJSON          bool
	Field           string
	IncludeInput    bool
	Concurrency     int
	ContinueOnError bool
}

// bindCommonFlags registers common flags on fs, preserving values already parsed on root.
func bindCommonFlags(fs *pflag.FlagSet, opts *CommonOpts) (extraHeaders, extraMedia *[]string) {
	eh := []string{}
	em := []string{}
	fs.StringVarP(&opts.Use, "use", "u", opts.Use, "Model entry from the config file (env: DECIDE_USE)")
	fs.StringVar(&opts.Config, "config", opts.Config, "Config file path (env: DECIDE_CONFIG)")
	fs.StringVarP(&opts.Provider, "provider", "p", opts.Provider, "Provider: openai, cloudflare, typesafe, perplexity, openrouter, liquid (env: DECIDE_PROVIDER)")
	fs.StringVarP(&opts.Model, "model", "m", opts.Model, "Model name (env: DECIDE_MODEL)")
	fs.StringVar(&opts.BaseURL, "base-url", opts.BaseURL, "Override provider API base URL (env: DECIDE_BASE_URL)")
	fs.StringVar(&opts.Timeout, "timeout", opts.Timeout, "Per-request timeout, e.g. 30s (env: DECIDE_TIMEOUT, default: 30s)")
	fs.StringVar(&opts.SafetyID, "safety-id", opts.SafetyID, "End-user safety identifier for OpenAI (env: DECIDE_SAFETY_ID)")
	fs.StringArrayVarP(&eh, "header", "H", nil, "Extra HTTP header 'Name: Value' (repeatable)")
	fs.BoolVarP(&opts.JSON, "json", "j", opts.JSON, "Output JSON (NDJSON in --lines/--ndjson mode)")
	fs.StringVarP(&opts.Input, "input", "i", opts.Input, "Input text directly instead of stdin")
	fs.StringVarP(&opts.File, "file", "f", opts.File, "Read input from file ('-' for stdin)")
	fs.BoolVar(&opts.JSONInput, "json-input", opts.JSONInput, "Parse input as JSON data instead of plain text")
	fs.StringArrayVar(&em, "media", nil, "Attach image, audio, or video file (repeatable)")
	fs.BoolVar(&opts.Lines, "lines", opts.Lines, "Stream mode: classify each line from stdin/--file")
	fs.BoolVar(&opts.NDJSON, "ndjson", opts.NDJSON, "Stream mode: classify each JSON line from stdin/--file")
	fs.StringVar(&opts.Field, "field", opts.Field, "Extract dot-path field from each --ndjson record as input")
	fs.BoolVar(&opts.IncludeInput, "include-input", opts.IncludeInput, "Include input in batch --json output")
	fs.IntVarP(&opts.Concurrency, "concurrency", "c", opts.Concurrency, "Concurrent requests in --lines/--ndjson mode")
	fs.BoolVar(&opts.ContinueOnError, "continue-on-error", opts.ContinueOnError, "In batch mode, keep going after item errors")
	return &eh, &em
}

func finalizeCommonFlags(fs *pflag.FlagSet, opts *CommonOpts, extraHeaders, extraMedia *[]string) {
	if fs.Changed("input") {
		opts.InputSet = true
	}
	if extraHeaders != nil && len(*extraHeaders) > 0 {
		opts.Headers = append(opts.Headers, *extraHeaders...)
	}
	if extraMedia != nil && len(*extraMedia) > 0 {
		opts.Media = append(opts.Media, *extraMedia...)
	}
}

func (o CommonOpts) isBatch() bool {
	return o.Lines || o.NDJSON
}

func (o CommonOpts) resolveTimeout(getenv func(string) string) (time.Duration, error) {
	raw := strings.TrimSpace(o.Timeout)
	if raw == "" && getenv != nil {
		raw = strings.TrimSpace(getenv("DECIDE_TIMEOUT"))
	}
	if raw == "" {
		return defaultTimeout, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("timeout must be positive, got %q", raw)
	}
	return d, nil
}

func parseHeaders(raw []string) (http.Header, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	h := make(http.Header, len(raw))
	for _, entry := range raw {
		name, value, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("invalid --header %q: expected 'Name: Value'", entry)
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if name == "" {
			return nil, fmt.Errorf("invalid --header %q: header name is empty", entry)
		}
		h.Add(name, value)
	}
	return h, nil
}

// validateInputModes rejects conflicting input flags before making any calls.
func validateInputModes(opts CommonOpts) error {
	if opts.Lines && opts.NDJSON {
		return usageErrorf("cannot combine --lines and --ndjson")
	}
	if opts.InputSet && opts.File != "" {
		return usageErrorf("cannot combine --input and --file")
	}
	if opts.InputSet && opts.isBatch() {
		return usageErrorf("cannot combine --input with --lines or --ndjson")
	}
	if opts.Field != "" && !opts.NDJSON {
		return usageErrorf("--field requires --ndjson")
	}
	if opts.JSONInput && opts.NDJSON {
		return usageErrorf("--json-input is redundant with --ndjson")
	}
	return nil
}

// loadMediaFiles reads attached media files and converts them to gai.Blocks.
func (a *App) loadMediaFiles(paths []string) ([]gai.Block, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	blocks := make([]gai.Block, 0, len(paths))
	for _, p := range paths {
		data, err := a.ReadFile(p)
		if err != nil {
			return nil, usageErrorf("read media %q: %v", p, err)
		}
		if len(data) == 0 {
			return nil, usageErrorf("media file %q is empty", p)
		}
		block, err := mediaBlock(p, data)
		if err != nil {
			return nil, usageErrorf("media %q: %v", p, err)
		}
		blocks = append(blocks, block)
	}
	return blocks, nil
}

func mediaBlock(path string, data []byte) (gai.Block, error) {
	mimeType := mimeFromExt(strings.ToLower(filepath.Ext(path)))
	if mimeType == "" {
		detected := http.DetectContentType(data)
		mimeType, _, _ = strings.Cut(detected, ";")
		mimeType = strings.TrimSpace(mimeType)
	}
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return gai.ImageBlock(data, mimeType), nil
	case strings.HasPrefix(mimeType, "audio/"):
		return gai.AudioBlock(data, mimeType), nil
	case strings.HasPrefix(mimeType, "video/"):
		return gai.Block{
			BlockType:    gai.Content,
			ModalityType: gai.Video,
			MimeType:     mimeType,
			Content:      gai.Str(base64.StdEncoding.EncodeToString(data)),
		}, nil
	default:
		return gai.Block{}, fmt.Errorf("unsupported media MIME type %q", mimeType)
	}
}

func mimeFromExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".m4a":
		return "audio/mp4"
	case ".aac":
		return "audio/aac"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	default:
		return ""
	}
}

// loadSingleInput builds classifier.Input for non-batch mode.
func (a *App) loadSingleInput(opts CommonOpts) (classifier.Input, error) {
	if err := validateInputModes(opts); err != nil {
		return classifier.Input{}, err
	}
	media, err := a.loadMediaFiles(opts.Media)
	if err != nil {
		return classifier.Input{}, err
	}

	var raw []byte
	var hasData bool

	switch {
	case opts.InputSet:
		raw = []byte(opts.Input)
		hasData = true
	case opts.File != "" && opts.File != "-":
		raw, err = a.ReadFile(opts.File)
		if err != nil {
			return classifier.Input{}, usageErrorf("read file %q: %v", opts.File, err)
		}
		hasData = true
	default:
		if a.IsTTY() {
			if len(media) > 0 {
				return classifier.Input{Media: media}, nil
			}
			return classifier.Input{}, usageErrorf("no input provided (pipe stdin, or pass --input, --file, or --media)")
		}
		raw, err = io.ReadAll(a.Stdin)
		if err != nil {
			return classifier.Input{}, runtimeErrorf("read stdin: %v", err)
		}
		if len(raw) == 0 {
			if len(media) > 0 {
				return classifier.Input{Media: media}, nil
			}
			return classifier.Input{}, usageErrorf("empty input on stdin (provide input text or pass --input, --file, or --media)")
		}
		hasData = true
	}

	var data any
	if hasData {
		if opts.JSONInput {
			data, err = decodeClassifierJSONData(raw)
			if err != nil {
				return classifier.Input{}, usageErrorf("parse --json-input: %v", err)
			}
		} else {
			data = string(raw)
		}
	}

	return classifier.Input{Data: data, Media: media}, nil
}

// openBatchReader returns the io.ReadCloser for --lines or --ndjson input.
func (a *App) openBatchReader(opts CommonOpts) (io.ReadCloser, error) {
	if err := validateInputModes(opts); err != nil {
		return nil, err
	}
	if opts.File != "" && opts.File != "-" {
		data, err := a.ReadFile(opts.File)
		if err != nil {
			return nil, usageErrorf("read file %q: %v", opts.File, err)
		}
		return io.NopCloser(bytes.NewReader(data)), nil
	}
	if a.IsTTY() {
		return nil, usageErrorf("no input provided for stream mode (pipe stdin or pass --file)")
	}
	return io.NopCloser(a.Stdin), nil
}

// batchItem is one item read lazily from --lines or --ndjson.
type batchItem struct {
	Index   int // 0-based emitted record index
	LineNum int // 1-based physical line number in the stream
	RawLine string
	Record  any // original decoded JSON value for --ndjson, or string for --lines
	Input   classifier.Input
}

// batchReader incrementally decodes --lines or --ndjson items from an io.Reader
// without buffering the entire stream to EOF.
type batchReader struct {
	scanner     *bufio.Scanner
	opts        CommonOpts
	sharedMedia []gai.Block
	lineNum     int
	index       int
}

func newBatchReader(r io.Reader, opts CommonOpts, sharedMedia []gai.Block) *batchReader {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxBatchLineBytes)
	return &batchReader{
		scanner:     scanner,
		opts:        opts,
		sharedMedia: sharedMedia,
	}
}

func (br *batchReader) Next() (batchItem, bool, error) {
	for br.scanner.Scan() {
		br.lineNum++
		line := br.scanner.Text()
		if br.opts.NDJSON {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			val, err := decodeJSONValue([]byte(trimmed))
			if err != nil {
				return batchItem{Index: br.index, LineNum: br.lineNum}, false, usageErrorf("line %d: invalid JSON: %v", br.lineNum, err)
			}
			dataVal := val
			if br.opts.Field != "" {
				extracted, err := extractDotField(val, br.opts.Field)
				if err != nil {
					return batchItem{Index: br.index, LineNum: br.lineNum}, false, usageErrorf("line %d: %v", br.lineNum, err)
				}
				dataVal = extracted
			}
			if err := checkClassifierDataType(dataVal); err != nil {
				return batchItem{Index: br.index, LineNum: br.lineNum}, false, usageErrorf("line %d: %v", br.lineNum, err)
			}
			item := batchItem{
				Index:   br.index,
				LineNum: br.lineNum,
				RawLine: line,
				Record:  val,
				Input:   classifier.Input{Data: dataVal, Media: br.sharedMedia},
			}
			br.index++
			return item, true, nil
		}

		var data any = line
		if br.opts.JSONInput {
			parsed, err := decodeClassifierJSONData([]byte(line))
			if err != nil {
				return batchItem{Index: br.index, LineNum: br.lineNum}, false, usageErrorf("line %d: invalid JSON: %v", br.lineNum, err)
			}
			data = parsed
		}
		item := batchItem{
			Index:   br.index,
			LineNum: br.lineNum,
			RawLine: line,
			Record:  line,
			Input:   classifier.Input{Data: data, Media: br.sharedMedia},
		}
		br.index++
		return item, true, nil
	}
	if err := br.scanner.Err(); err != nil {
		return batchItem{Index: br.index, LineNum: br.lineNum}, false, runtimeErrorf("read stream: %v", err)
	}
	return batchItem{}, false, nil
}

func decodeJSONValue(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("unexpected trailing data after JSON value")
	}
	return val, nil
}

func decodeClassifierJSONData(raw []byte) (any, error) {
	val, err := decodeJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if err := checkClassifierDataType(val); err != nil {
		return nil, err
	}
	return val, nil
}

func checkClassifierDataType(val any) error {
	switch val.(type) {
	case string, map[string]any, []any:
		return nil
	default:
		return fmt.Errorf("input JSON must be a string, object, or array")
	}
}

func extractDotField(root any, path string) (any, error) {
	cur := root
	parts := strings.Split(path, ".")
	for _, part := range parts {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("field %q: expected JSON object at %q", path, part)
		}
		next, exists := obj[part]
		if !exists {
			return nil, fmt.Errorf("field %q not found", path)
		}
		cur = next
	}
	return cur, nil
}

// parseExactNumber parses a bounded JSON number into *big.Rat, matching
// gai/x/classifier's length and exponent guards to avoid excessive allocations.
func parseExactNumber(raw string) (*big.Rat, json.Number, error) {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) == 0 || len(trimmed) > 256 || !json.Valid([]byte(trimmed)) || !strings.ContainsRune("-0123456789", rune(trimmed[0])) {
		return nil, "", fmt.Errorf("invalid number %q", raw)
	}
	if _, exponent, found := strings.Cut(strings.ToLower(trimmed), "e"); found {
		n, err := strconv.Atoi(exponent)
		if err != nil || n < -10000 || n > 10000 {
			return nil, "", fmt.Errorf("numeric exponent out of range in %q", raw)
		}
	}
	r, ok := new(big.Rat).SetString(trimmed)
	if !ok {
		return nil, "", fmt.Errorf("invalid number %q", raw)
	}
	return r, json.Number(trimmed), nil
}

// parseExactProbability parses a decimal probability/threshold in [0, 1].
func parseExactProbability(raw string) (*big.Rat, json.Number, error) {
	r, num, err := parseExactNumber(raw)
	if err != nil {
		return nil, "", err
	}
	if r.Sign() < 0 || r.Cmp(big.NewRat(1, 1)) > 0 {
		return nil, "", fmt.Errorf("must be between 0 and 1, got %q", raw)
	}
	return r, num, nil
}

// compareProbability compares a provider's json.Number probability against threshold.
// Returns true if prob >= threshold.
func compareProbability(prob json.Number, threshold *big.Rat) (bool, error) {
	r, _, err := parseExactNumber(prob.String())
	if err != nil {
		return false, fmt.Errorf("provider returned non-numeric probability %q", prob)
	}
	return r.Cmp(threshold) >= 0, nil
}

// parseBound parses an Estimate/Forecast bound: ISO date (YYYY-MM-DD) or json.Number.
func parseBound(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("bound must not be empty")
	}
	if _, err := time.Parse(time.DateOnly, trimmed); err == nil {
		return trimmed, nil
	}
	if json.Valid([]byte(trimmed)) && strings.ContainsRune("-0123456789", rune(trimmed[0])) {
		return json.Number(trimmed), nil
	}
	return nil, fmt.Errorf("invalid bound %q (expected a number or YYYY-MM-DD date)", raw)
}

// parseStep parses an Estimate/Forecast step: "month", "year", or json.Number.
func parseStep(raw string) (any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if trimmed == "month" || trimmed == "year" {
		return trimmed, nil
	}
	if json.Valid([]byte(trimmed)) && strings.ContainsRune("-0123456789", rune(trimmed[0])) {
		return json.Number(trimmed), nil
	}
	return nil, fmt.Errorf("invalid step %q (expected a positive number, 'month', or 'year')", raw)
}

// splitNameDesc parses "value=description" or "value".
func splitNameDesc(raw string) (string, any) {
	name, desc, hasDesc := strings.Cut(raw, "=")
	if !hasDesc || desc == "" {
		return name, nil
	}
	return name, desc
}
