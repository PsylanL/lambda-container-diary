// Container Diary 🐾 — a tiny Lambda that shows you what Lambda is doing behind the curtain.
//
// Every response tells you:
//   - whether you hit a COLD start (a brand-new execution environment) or a WARM one
//   - the random "name" of the container that served you (so you can see reuse + scale-out)
//   - how many times that container has been invoked
//   - a guestbook stored in /tmp (survives warm starts, vanishes with the container)
//   - live values from the invocation context (request ID, ms left before timeout, memory, region)
//
// Call it through a Function URL:  https://<id>.lambda-url.<region>.on.aws/?name=<any name>&nap=300
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-lambda-go/lambdacontext"
)

// ─── INIT PHASE ────────────────────────────────────────────────────────────────
// Package-level code runs ONCE per execution environment, before the first request.
// Anything you put here (DB clients, config, SDK clients) is reused by warm invocations.
var (
	containerName = randomName()
	bornAt        = time.Now()
	invocations   atomic.Int64
)

const guestbookPath = "/tmp/guestbook.txt" // /tmp is per-container scratch space (512 MB by default)

var (
	adjectives = []string{"Sleepy", "Turbo", "Caffeinated", "Brave", "Sneaky", "Majestic", "Chill", "Grumpy", "Dancing", "Serverless"}
	critters   = []string{"Capybara", "Toucan", "Condor", "Jaguar", "Hummingbird", "Sloth", "Axolotl", "Llama", "Spectacled Bear", "Poison Dart Frog"}
	fortunes   = []string{
		"You will pay only for the milliseconds you use. Spend them wisely.",
		"A cold start is just a container saying good morning.",
		"Your code runs on someone else's computer, and that's fine.",
		"Idempotency will save you from a retry you didn't see coming.",
		"Put your SDK clients outside the handler and your p99 will thank you.",
		"The 15-minute timeout is a limit, not a goal.",
		"Today you scale to zero. Tomorrow, to a thousand.",
		"Provisioned Concurrency: for when you refuse to wait for coffee.",
	}
)

func randomName() string {
	return adjectives[rand.IntN(len(adjectives))] + " " + critters[rand.IntN(len(critters))]
}

// ─── RESPONSE SHAPE ────────────────────────────────────────────────────────────
type diaryEntry struct {
	Greeting  string        `json:"greeting"`
	Start     string        `json:"start"`
	Container containerInfo `json:"container"`
	Request   requestInfo   `json:"request"`
	Guestbook []string      `json:"guestbook_last_5"`
	Fortune   string        `json:"fortune"`
	Tip       string        `json:"tip"`
}

type containerInfo struct {
	Name           string `json:"name"`
	AgeSeconds     int64  `json:"age_seconds"`
	TimesInvoked   int64  `json:"times_invoked"`
	GuestbookSize  int    `json:"guestbook_entries_in_tmp"`
	InitDurationMs string `json:"init_duration"`
}

type requestInfo struct {
	RequestID        string `json:"request_id"`
	Function         string `json:"function"`
	Version          string `json:"version"`
	MemoryMB         string `json:"memory_mb"`
	Region           string `json:"region"`
	NappedMs         int    `json:"napped_ms"`
	MsLeftBeforeKill int64  `json:"ms_left_before_timeout"`
}

// ─── HANDLER ───────────────────────────────────────────────────────────────────
func handler(ctx context.Context, req events.LambdaFunctionURLRequest) (events.LambdaFunctionURLResponse, error) {
	// A browser asks for /favicon.ico after every page load. Answer with an empty
	// response before counting, so one page load counts as one visit.
	// Lambda still runs and bills this request.
	if req.RawPath == "/favicon.ico" {
		return events.LambdaFunctionURLResponse{StatusCode: 204}, nil
	}

	n := invocations.Add(1)
	isCold := n == 1

	visitor := strings.TrimSpace(req.QueryStringParameters["name"])
	if visitor == "" {
		visitor = "mysterious stranger"
	}
	if len(visitor) > 40 {
		visitor = visitor[:40]
	}

	// ?nap=500 sleeps for 500 ms so you can watch ms_left_before_timeout shrink.
	// It respects the context deadline, just like real code should.
	napped := 0
	if nap, err := strconv.Atoi(req.QueryStringParameters["nap"]); err == nil && nap > 0 {
		nap = min(nap, 10_000)
		select {
		case <-time.After(time.Duration(nap) * time.Millisecond):
			napped = nap
		case <-ctx.Done():
			return jsonResponse(504, map[string]string{"error": "Lambda pulled the plug mid-nap 😴⚡ (timeout hit)"})
		}
	}

	book := signGuestbook(fmt.Sprintf("%s — %s", visitor, time.Now().UTC().Format("15:04:05")))

	start := fmt.Sprintf("🔥 WARM start: this container has already served %d request(s)", n-1)
	initHint := "skipped (container was already warm)"
	if isCold {
		start = "❄️ COLD start: a brand-new execution environment was just created for you"
		initHint = "check the REPORT line in CloudWatch Logs for 'Init Duration'"
	}

	lc, _ := lambdacontext.FromContext(ctx)
	requestID := ""
	if lc != nil {
		requestID = lc.AwsRequestID
	}
	msLeft := int64(-1)
	if deadline, ok := ctx.Deadline(); ok {
		msLeft = time.Until(deadline).Milliseconds()
	}

	entry := diaryEntry{
		Greeting: fmt.Sprintf("¡Hola, %s! You were served by %s 🐾", visitor, containerName),
		Start:    start,
		Container: containerInfo{
			Name:           containerName,
			AgeSeconds:     int64(time.Since(bornAt).Seconds()),
			TimesInvoked:   n,
			GuestbookSize:  len(book),
			InitDurationMs: initHint,
		},
		Request: requestInfo{
			RequestID:        requestID,
			Function:         lambdacontext.FunctionName,
			Version:          lambdacontext.FunctionVersion,
			MemoryMB:         strconv.Itoa(lambdacontext.MemoryLimitInMB),
			Region:           os.Getenv("AWS_REGION"),
			NappedMs:         napped,
			MsLeftBeforeKill: msLeft,
		},
		Guestbook: lastN(book, 5),
		Fortune:   fortunes[rand.IntN(len(fortunes))],
		Tip:       "Fire 20 requests at once and watch new critters appear: that's Lambda scaling out.",
	}

	// Structured log line — shows up in CloudWatch Logs, handy for Logs Insights queries.
	fmt.Printf(`{"event":"visit","container":%q,"cold":%t,"invocation":%d,"visitor":%q}`+"\n",
		containerName, isCold, n, visitor)

	return jsonResponse(200, entry)
}

// signGuestbook appends a line to /tmp and returns every line written by THIS container.
func signGuestbook(line string) []string {
	if f, err := os.OpenFile(guestbookPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, line)
		f.Close()
	}
	f, err := os.Open(guestbookPath)
	if err != nil {
		return []string{line}
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	return lines
}

func lastN(s []string, n int) []string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

func jsonResponse(status int, body any) (events.LambdaFunctionURLResponse, error) {
	b, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return events.LambdaFunctionURLResponse{StatusCode: 500}, err
	}
	return events.LambdaFunctionURLResponse{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "application/json; charset=utf-8"},
		Body:       string(b),
	}, nil
}

func main() {
	lambda.Start(handler)
}
