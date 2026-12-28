package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

type obj = map[string]any

type seedStats struct {
	created    map[string]int
	issues     []issue
	docs       map[string]map[string]obj // endpoint -> tag -> detail
	markers    map[string]map[string]string
	admin      *client
	currentMod string
}

type issue struct {
	module string
	step   string
	err    string
}

type client struct {
	base   string
	origin string
	http   *http.Client
	stats  *seedStats
}

func newStats() *seedStats {
	return &seedStats{
		created:    map[string]int{},
		docs:       map[string]map[string]obj{},
		markers:    map[string]map[string]string{},
		currentMod: "general",
	}
}

func newClient(base, origin string, stats *seedStats) *client {
	jar, _ := cookiejar.New(nil)
	return &client{
		base:   strings.TrimRight(base, "/"),
		origin: origin,
		http:   &http.Client{Jar: jar, Timeout: 60 * time.Second},
		stats:  stats,
	}
}

func (c *client) module(name string) {
	c.stats.currentMod = name
	log.Printf("== %s ==", name)
}

func (c *client) bump(n int) {
	if n > 0 {
		c.stats.created[c.stats.currentMod] += n
	}
}

func (c *client) recordIssue(step string, err any) {
	msg := fmt.Sprint(err)
	if len(msg) > 400 {
		msg = msg[:400] + "..."
	}
	c.stats.issues = append(c.stats.issues, issue{
		module: c.stats.currentMod,
		step:   step,
		err:    msg,
	})
	log.Printf("  [issue] %s: %s", step, msg)
}

// run isolates a step so one API error is recorded and does not stop unrelated modules.
func (c *client) run(step string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			c.recordIssue(step, r)
		}
	}()
	fn()
}

func (c *client) login(email, password string) {
	c.send("POST", "/api/auth/login", obj{"email": email, "password": password}, "")
}

// trySend performs an HTTP request and returns (status, response, error).
func (c *client) trySend(method, path string, body any, idempotencyKey string) (int, obj, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.origin)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return res.StatusCode, nil, fmt.Errorf("%s %s: %w", method, path, err)
	}
	if res.StatusCode >= 300 {
		return res.StatusCode, nil, fmt.Errorf("%s %s: %d %s", method, path, res.StatusCode, strings.TrimSpace(string(raw)))
	}
	out := obj{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			// Non-JSON responses (HTML print / XML / CSV) are fine if caller ignores body.
			out["_raw"] = string(raw)
		}
	}
	return res.StatusCode, out, nil
}

func (c *client) send(method, path string, body any, idempotencyKey string) obj {
	_, out, err := c.trySend(method, path, body, idempotencyKey)
	if err != nil {
		panic(err)
	}
	return out
}

// record unwraps the optional {"data": {...}} envelope.
func record(o obj) obj {
	if o == nil {
		return obj{}
	}
	if data, ok := o["data"].(obj); ok {
		return data
	}
	return o
}

func (c *client) list(path string) []obj {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	res := c.send("GET", path+sep+"limit=500", nil, "")
	return toSlice(res["data"])
}

func (c *client) tryList(path string) ([]obj, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	_, res, err := c.trySend("GET", path+sep+"limit=500", nil, "")
	if err != nil {
		return nil, err
	}
	return toSlice(res["data"]), nil
}

func toSlice(v any) []obj {
	switch t := v.(type) {
	case []any:
		out := make([]obj, 0, len(t))
		for _, item := range t {
			if m, ok := item.(obj); ok {
				out = append(out, m)
			}
		}
		return out
	case obj:
		// Handle paginated envelopes like {"items": [...]} or {"rows": [...]}.
		for _, k := range []string{"items", "rows", "data"} {
			if s, ok := t[k].([]any); ok {
				return toSlice(s)
			}
		}
	}
	return []obj{}
}

func str(o obj, key string) string {
	if o == nil {
		return ""
	}
	switch v := o[key].(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case fmt.Stringer:
		return v.String()
	case float64:
		return fmt.Sprintf("%.0f", v)
	case int:
		return fmt.Sprint(v)
	case int64:
		return fmt.Sprint(v)
	}
	return ""
}

func lines(doc obj) []obj {
	return toSlice(doc["lines"])
}

// ensure returns the id of the record whose key field equals value, creating it if missing.
func (c *client) ensure(path, key, value string, body obj) string {
	for _, row := range c.list(path) {
		if strings.EqualFold(str(row, key), value) {
			return str(row, "id")
		}
	}
	body[key] = value
	created := record(c.send("POST", path, body, ""))
	c.bump(1)
	return str(created, "id")
}

// ensureBy returns the id of a record matching a custom predicate, creating it if missing.
func (c *client) ensureBy(path string, match func(obj) bool, body obj) string {
	for _, row := range c.list(path) {
		if match(row) {
			return str(row, "id")
		}
	}
	created := record(c.send("POST", path, body, ""))
	c.bump(1)
	return str(created, "id")
}

// document creates a draft once, identified by a marker stored in /api/system/seed-markers
// (keeps user-visible notes/descriptions free of technical "[seed:...]" tags).
func (c *client) document(path, marker, field string, body obj) obj {
	return c.documentList(path, path, marker, field, body)
}

func (c *client) markerClient() *client {
	if c.stats != nil && c.stats.admin != nil {
		return c.stats.admin
	}
	return c
}

func (c *client) loadMarkers(listPath string) map[string]string {
	if m, ok := c.stats.markers[listPath]; ok {
		return m
	}
	m := map[string]string{}
	if _, resp, err := c.markerClient().trySend("GET", "/api/system/seed-markers?listPath="+listPath, nil, ""); err == nil {
		if data, ok := resp["data"].(map[string]any); ok {
			for k, v := range data {
				if s, ok := v.(string); ok && s != "" {
					m[k] = s
				}
			}
		}
	}
	c.stats.markers[listPath] = m
	return m
}

func (c *client) saveMarker(listPath, marker, docID string) {
	if docID == "" {
		return
	}
	if c.stats.markers[listPath] == nil {
		c.stats.markers[listPath] = map[string]string{}
	}
	c.stats.markers[listPath][marker] = docID
	_, _, _ = c.markerClient().trySend("PUT", "/api/system/seed-markers", obj{
		"listPath": listPath,
		"marker":   marker,
		"docId":    docID,
	}, "")
}

func (c *client) documentList(listPath, postPath, marker, field string, body obj) obj {
	markers := c.loadMarkers(listPath)
	if docID, ok := markers[marker]; ok && docID != "" {
		if _, d, err := c.trySend("GET", listPath+"/"+docID, nil, ""); err == nil {
			return record(d)
		}
	}
	// Backwards compatibility: if an older DB already contains "[seed:marker]" in text, reuse it.
	legacyTag := "[seed:" + marker + "]"
	index, ok := c.stats.docs[listPath]
	if !ok {
		index = map[string]obj{}
		for _, row := range c.list(listPath) {
			id := str(row, "id")
			detail := row
			if id != "" {
				if _, d, err := c.trySend("GET", listPath+"/"+id, nil, ""); err == nil {
					detail = record(d)
				}
			}
			for _, f := range []string{"notes", "memo", "reason", "description", "note"} {
				text := str(detail, f)
				if start := strings.Index(text, "[seed:"); start >= 0 {
					if end := strings.Index(text[start:], "]"); end >= 0 {
						index[text[start:start+end+1]] = detail
					}
				}
			}
		}
		c.stats.docs[listPath] = index
	}
	if found, ok := index[legacyTag]; ok {
		id := str(found, "id")
		c.saveMarker(listPath, marker, id)
		if id != "" {
			if _, d, err := c.trySend("GET", listPath+"/"+id, nil, ""); err == nil {
				return record(d)
			}
		}
		return found
	}
	created := record(c.send("POST", postPath, body, ""))
	id := str(created, "id")
	c.saveMarker(listPath, marker, id)
	c.bump(1)
	if id != "" {
		if _, d, err := c.trySend("GET", listPath+"/"+id, nil, ""); err == nil {
			return record(d)
		}
	}
	return created
}

// transition runs verb (post, dispatch, submit, cancel, release, etc.) when doc is in status from.
func (c *client) transition(path string, doc obj, from, verb string) obj {
	if from != "" && str(doc, "status") != from {
		return doc
	}
	id := str(doc, "id")
	payload := obj{}
	if v, ok := doc["version"]; ok && v != nil {
		payload["version"] = v
	}
	c.send("POST", path+"/"+id+"/"+verb, payload, "seed-"+verb+"-"+id)
	return record(c.send("GET", path+"/"+id, nil, ""))
}

func (c *client) transitionWith(path string, doc obj, from, verb string, extra obj) obj {
	if from != "" && str(doc, "status") != from {
		return doc
	}
	id := str(doc, "id")
	payload := obj{}
	if v, ok := doc["version"]; ok && v != nil {
		payload["version"] = v
	}
	for k, v := range extra {
		payload[k] = v
	}
	c.send("POST", path+"/"+id+"/"+verb, payload, "seed-"+verb+"-"+id)
	return record(c.send("GET", path+"/"+id, nil, ""))
}

func (c *client) post(path, marker, field string, body obj) obj {
	return c.transition(path, c.document(path, marker, field, body), "draft", "post")
}

// ---- date helpers ----

// day returns a YYYY-MM-DD date n days ago, clamped to Jan 1 of the current year
// so documents stay inside the seeded fiscal year.
func day(n int) string {
	now := time.Now()
	d := now.AddDate(0, 0, -n)
	startOfYear := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, d.Location())
	if d.Before(startOfYear) {
		d = startOfYear
	}
	if d.After(now) {
		d = now
	}
	return d.Format("2006-01-02")
}

// monthDay returns YYYY-MM-DD for a given month (1..12) and day of the current year,
// clamped to today so no future postings occur.
func monthDay(month, dom int) string {
	now := time.Now()
	d := time.Date(now.Year(), time.Month(month), dom, 0, 0, 0, 0, now.Location())
	last := time.Date(now.Year(), time.Month(month)+1, 0, 0, 0, 0, 0, now.Location())
	if d.After(last) {
		d = last
	}
	if d.After(now) {
		d = now
	}
	return d.Format("2006-01-02")
}

func later(days int) string {
	return time.Now().AddDate(0, 0, days).Format("2006-01-02")
}

func dated(n int, body obj) obj {
	d := day(n)
	body["docDate"], body["postingDate"] = d, d
	return body
}

func datedStr(d string, body obj) obj {
	body["docDate"], body["postingDate"] = d, d
	return body
}

// ---- exact decimal helpers (no float64 for money) ----

// pctOf computes exact integer percentage: floor(amount * pct / 100).
func pctOf(amountStr string, pct int64) string {
	r := new(big.Rat)
	if _, ok := r.SetString(strings.TrimSpace(amountStr)); !ok {
		panic("invalid decimal amount: " + amountStr)
	}
	r.Mul(r, big.NewRat(pct, 100))
	num := new(big.Int).Set(r.Num())
	den := new(big.Int).Set(r.Denom())
	q := new(big.Int).Quo(num, den)
	return q.String()
}

func decAdd(a, b string) string {
	ra, ok1 := new(big.Rat).SetString(strings.TrimSpace(a))
	rb, ok2 := new(big.Rat).SetString(strings.TrimSpace(b))
	if !ok1 || !ok2 {
		panic("invalid decimal add: " + a + " + " + b)
	}
	ra.Add(ra, rb)
	q := new(big.Int).Quo(ra.Num(), ra.Denom())
	return q.String()
}

func decPos(a string) bool {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(a))
	return ok && r.Sign() > 0
}
