package upstream

// Usage is read only from upstream event metadata, never from generated content.
type Usage struct{ Input, Output, Total int64 }
type UsageSink func(Usage)

func eventUsage(event map[string]any) (Usage, bool) {
	raw, _ := event["usage"].(map[string]any)
	if response, ok := event["response"].(map[string]any); ok && raw == nil {
		raw, _ = response["usage"].(map[string]any)
	}
	read := func(keys ...string) (int64, bool) {
		for _, k := range keys {
			if n, ok := raw[k].(float64); ok && n >= 0 && n <= 1e12 && float64(int64(n)) == n {
				return int64(n), true
			}
		}
		return 0, false
	}
	in, i := read("input_tokens", "prompt_tokens")
	out, o := read("output_tokens", "completion_tokens")
	total, t := read("total_tokens")
	if !t {
		if !i || !o {
			return Usage{}, false
		}
		total = in + out
	}
	return Usage{in, out, total}, total >= in+out
}
func (c *CodexAPI) WithUsage(s UsageSink) *CodexAPI                 { c.UsageSink = s; return c }
func (c *OpenAIBackendAPI) WithUsage(s UsageSink) *OpenAIBackendAPI { c.UsageSink = s; return c }
