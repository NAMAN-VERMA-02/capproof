// Package meter reads the parts of an LLM request and response that decide what a
// call costs. Requests are read defensively, because a gateway and a provider that
// disagree about a field can be played against each other.
package meter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/NAMAN-VERMA-02/capproof/internal/money"
)

// Request is what a gateway must know about a call before forwarding it.
type Request struct {
	Model     string
	MaxOutput int64
	Stream    bool
	// HasUsageOption reports that the client set stream_options itself.
	HasUsageOption bool
	// ExtraInput is how many input tokens the provider may add beyond the body.
	ExtraInput int64
}

// allowed lists the request fields whose cost is understood: they are priced below,
// change no price, or are plain text that the size of the body already bounds. All
// others are refused. New API features keep arriving that bill for things the body
// does not show, such as a conversation kept on the server or a web search.
var allowed = func() map[string]bool {
	m := map[string]bool{}
	for _, name := range strings.Fields(`
		model messages max_tokens max_completion_tokens n stream stream_options service_tier
		system tools tool_choice metadata temperature top_p
		cache_control context_management output_config stop_sequences thinking top_k
		frequency_penalty function_call functions logit_bias logprobs modalities parallel_tool_calls
		presence_penalty prompt_cache_key prompt_cache_retention reasoning_effort response_format
		safety_identifier seed stop store top_logprobs user verbosity`) {
		m[name] = true
	}
	return m
}()

// textBlocks are the content types that are text, so no larger than their bytes.
// Images, audio and documents are not: a short link can stand for a long file.
var textBlocks = map[string]bool{
	"text": true, "refusal": true, "tool_use": true, "tool_result": true,
	"thinking": true, "redacted_thinking": true, "search_result": true,
}

// toolPrompt is held for the prompt a provider adds when a request has tools, and
// again for each of its own tool definitions. Anthropic documents at most 804 tokens
// for the first and 974 for the second (pricing page, read on 2026-12-29).
const toolPrompt = 1000

// Inspect walks a request body. It refuses anything whose cost it cannot bound:
// unknown, repeated or wrongly cased fields, content other than text, tools that run
// at the provider, more than one choice, and settings known to raise the price.
func Inspect(body []byte) (Request, error) {
	var req Request
	if !json.Valid(body) { // exactly one document, and no deeper than the decoder allows
		return req, errJSON
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	doc, err := decode(dec)
	if err != nil {
		return req, err
	}
	fields, ok := doc.(map[string]any)
	if !ok {
		return req, errors.New("the request must be a JSON object")
	}
	for name, value := range fields {
		if !allowed[name] {
			return req, fmt.Errorf("the field %q may change what the call costs, so it is refused", name)
		}
		if err := req.apply(name, value); err != nil {
			return req, err
		}
	}
	if req.MaxOutput == 0 {
		// Without an output limit the worst case is unbounded, so no hold can be sound.
		return req, errors.New("a positive max_tokens is required to bound the cost")
	}
	return req, nil
}

var errJSON = errors.New("the request is not valid JSON")

// decode reads one JSON value and refuses a repeated key at any depth, because the
// provider may keep the other one.
func decode(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, errJSON
	}
	switch tok {
	case json.Delim('{'):
		object := map[string]any{}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return nil, errJSON
			}
			name, ok := tok.(string)
			if !ok {
				return nil, errJSON
			}
			if _, seen := object[name]; seen {
				return nil, fmt.Errorf("the field %q is repeated, so the cost is ambiguous", name)
			}
			if object[name], err = decode(dec); err != nil {
				return nil, err
			}
		}
		if _, err := dec.Token(); err != nil {
			return nil, errJSON
		}
		return object, nil
	case json.Delim('['):
		list := []any{}
		for dec.More() {
			value, err := decode(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, value)
		}
		if _, err := dec.Token(); err != nil {
			return nil, errJSON
		}
		return list, nil
	}
	return tok, nil
}

func positive(value any) (int64, bool) {
	number, ok := value.(json.Number)
	if !ok {
		return 0, false
	}
	n, err := number.Int64()
	return n, err == nil && n > 0
}

func (r *Request) apply(field string, value any) error {
	switch field {
	case "model":
		model, ok := value.(string)
		if !ok {
			return errors.New("model must be a string")
		}
		r.Model = model
	case "max_tokens", "max_completion_tokens":
		n, ok := positive(value)
		if !ok {
			return fmt.Errorf("%s must be a positive integer", field)
		}
		r.MaxOutput = max(r.MaxOutput, n)
	case "n":
		if n, ok := positive(value); !ok || n != 1 {
			return errors.New("only n=1 can be held for")
		}
	case "stream":
		stream, ok := value.(bool)
		if !ok {
			return errors.New("stream must be true or false")
		}
		r.Stream = stream
	case "stream_options":
		r.HasUsageOption = true
	case "service_tier":
		if value != "auto" && value != "default" && value != "standard_only" {
			return fmt.Errorf("service_tier %v may raise the price, so it is refused", value)
		}
	case "modalities":
		if list, ok := value.([]any); value != nil && (!ok || len(list) != 1 || list[0] != "text") {
			return errors.New("only text output can be held for")
		}
	case "context_management":
		return checkEdits(value)
	case "system":
		return checkContent(value)
	case "messages":
		return checkMessages(value)
	case "tools":
		return r.applyTools(value)
	}
	return nil
}

func checkMessages(value any) error {
	list, ok := value.([]any)
	if !ok {
		return errors.New("messages must be an array")
	}
	for _, item := range list {
		message, ok := item.(map[string]any)
		if !ok {
			return errors.New("every message must be an object")
		}
		if message["audio"] != nil {
			return errors.New("audio is refused, because its cost cannot be bounded before the call")
		}
		if err := checkContent(message["content"]); err != nil {
			return err
		}
	}
	return nil
}

// checkContent accepts a string or a list of text blocks.
func checkContent(value any) error {
	switch content := value.(type) {
	case nil, string:
		return nil
	case []any:
		for _, item := range content {
			block, ok := item.(map[string]any)
			if !ok {
				return errors.New("every content block must be an object")
			}
			kind, _ := block["type"].(string)
			if !textBlocks[kind] {
				return fmt.Errorf("content of type %q is refused, because its cost cannot be bounded before the call; only text can", kind)
			}
			if err := checkContent(block["content"]); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("content must be text or a list of blocks")
}

// checkEdits lets a request drop old content, and refuses to have it summarised: the
// provider bills that as an extra call.
func checkEdits(value any) error {
	management, _ := value.(map[string]any)
	edits, _ := management["edits"].([]any)
	for _, item := range edits {
		edit, _ := item.(map[string]any)
		if kind, _ := edit["type"].(string); !strings.HasPrefix(kind, "clear_") {
			return fmt.Errorf("the context edit %q may be billed as an extra call, so it is refused", kind)
		}
	}
	return nil
}

// applyTools accepts tools that the client runs. A tool that runs at the provider has
// its own price and can fetch any amount of input.
func (r *Request) applyTools(value any) error {
	if value == nil {
		return nil
	}
	list, ok := value.([]any)
	if !ok {
		return errors.New("tools must be an array")
	}
	if len(list) > 0 {
		r.ExtraInput = toolPrompt
	}
	for _, item := range list {
		tool, ok := item.(map[string]any)
		if !ok {
			return errors.New("every tool must be an object")
		}
		kind, _ := tool["type"].(string)
		switch {
		case tool["type"] == nil, kind == "function", kind == "custom":
		case strings.HasPrefix(kind, "bash_"), strings.HasPrefix(kind, "text_editor_"):
			r.ExtraInput += toolPrompt
		default:
			return fmt.Errorf("the tool type %q is refused, because its cost cannot be bounded before the call", kind)
		}
	}
	return nil
}

// Rates are the prices of one model, per token.
type Rates struct {
	Input, Output, CacheWrite, CacheRead money.Pico
}

// Tracker keeps the latest usage seen in a response. Streams report usage
// cumulatively, so the last value wins, and malformed usage makes the cost unknown.
type Tracker struct {
	Rates                                Rates
	input, output, cacheWrite, cacheRead *int64
	malformed, finished                  bool
}

// Feed takes one JSON document, or the payload of one SSE data line.
func (t *Tracker) Feed(data []byte) {
	data = bytes.TrimSpace(data)
	if string(data) == "[DONE]" {
		t.finished = true
		return
	}
	if len(data) == 0 || data[0] != '{' {
		return
	}
	var doc struct {
		Type    string          `json:"type"`
		Usage   json.RawMessage `json:"usage"`
		Message struct {
			Usage json.RawMessage `json:"usage"`
		} `json:"message"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return
	}
	if doc.Type == "message_stop" {
		t.finished = true
	}
	for _, raw := range []json.RawMessage{doc.Usage, doc.Message.Usage} {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var f struct {
			PromptTokens     *int64 `json:"prompt_tokens"`
			CompletionTokens *int64 `json:"completion_tokens"`
			InputTokens      *int64 `json:"input_tokens"`
			OutputTokens     *int64 `json:"output_tokens"`
			CacheWrite       *int64 `json:"cache_creation_input_tokens"`
			CacheRead        *int64 `json:"cache_read_input_tokens"`
		}
		if json.Unmarshal(raw, &f) != nil {
			t.malformed = true
			continue
		}
		assign := func(dst **int64, values ...*int64) {
			for _, v := range values {
				if v != nil {
					*dst = v
				}
			}
		}
		assign(&t.input, f.PromptTokens, f.InputTokens)
		assign(&t.output, f.CompletionTokens, f.OutputTokens)
		assign(&t.cacheWrite, f.CacheWrite)
		assign(&t.cacheRead, f.CacheRead)
	}
}

// Finished reports that a stream reached its terminator. A stream cut off cleanly
// also ends in EOF, with usage that stops early, so EOF alone proves nothing.
func (t *Tracker) Finished() bool { return t.finished }

// Cost returns the cost of the usage seen, and whether it is known.
func (t *Tracker) Cost() (money.Pico, bool) {
	if t.malformed || t.input == nil || t.output == nil {
		return 0, false
	}
	total := money.Pico(0)
	for _, part := range []struct {
		tokens *int64
		rate   money.Pico
	}{{t.input, t.Rates.Input}, {t.output, t.Rates.Output}, {t.cacheWrite, t.Rates.CacheWrite}, {t.cacheRead, t.Rates.CacheRead}} {
		if part.tokens == nil {
			continue
		}
		if *part.tokens < 0 {
			return 0, false
		}
		total = money.Add(total, money.Mul(part.rate, *part.tokens))
	}
	return total, true
}
