package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambdacontext"
)

// Simulates two invocations hitting the same container: first cold, then warm.
func TestColdThenWarm(t *testing.T) {
	os.Remove(guestbookPath)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = lambdacontext.NewContext(ctx, &lambdacontext.LambdaContext{AwsRequestID: "test-123"})

	call := func(name string) diaryEntry {
		res, err := handler(ctx, events.LambdaFunctionURLRequest{
			QueryStringParameters: map[string]string{"name": name, "nap": "50"},
		})
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("status %d err %v", res.StatusCode, err)
		}
		var e diaryEntry
		json.Unmarshal([]byte(res.Body), &e)
		t.Log(res.Body)
		return e
	}

	first := call("Dylan")
	second := call("Ana")

	if !strings.Contains(first.Start, "COLD") || !strings.Contains(second.Start, "WARM") {
		t.Fatalf("expected cold then warm, got %q / %q", first.Start, second.Start)
	}
	if first.Container.Name != second.Container.Name {
		t.Fatal("same container should keep its name")
	}
	if len(second.Guestbook) != 2 {
		t.Fatalf("guestbook should have 2 entries, got %v", second.Guestbook)
	}
}

// A browser's favicon request must not count as a visit or sign the guestbook.
func TestFaviconIsNotCounted(t *testing.T) {
	before := invocations.Load()
	res, err := handler(context.Background(), events.LambdaFunctionURLRequest{RawPath: "/favicon.ico"})
	if err != nil || res.StatusCode != 204 || res.Body != "" {
		t.Fatalf("want empty 204, got status %d body %q err %v", res.StatusCode, res.Body, err)
	}
	if after := invocations.Load(); after != before {
		t.Fatalf("favicon changed the counter from %d to %d", before, after)
	}
}
