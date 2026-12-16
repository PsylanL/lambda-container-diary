# A real run, step by step

This page is the diary of one afternoon with Container Diary, on December 16, 2026. Every name, time, and number below comes from the function's CloudWatch logs. Times are UTC.

Each response from the function names the execution environment that served it, such as "Turbo Spectacled Bear". An execution environment is a small, isolated machine that Lambda creates to run your code. The name is picked at random when the environment starts, so a new name means a new environment.

## The cast

These are all the environments that appeared, in order of birth.

| Born at | Environment | Why it was born | Requests it served |
|---|---|---|---|
| 21:29:02 | Dancing Hummingbird | First call after a settings change | 1 |
| 21:52:15 | Dancing Poison Dart Frog | First call after a code upload | 1 |
| 21:54:19 | Turbo Spectacled Bear | First call after a second code upload | 15 |
| 22:00:03 | Sleepy Poison Dart Frog | Burst 1 needed more environments | 6 |
| 22:00:03 | Brave Hummingbird | Burst 1 | 3 |
| 22:00:03 | Caffeinated Sloth | Burst 1 | 2 |
| 22:00:03 | Caffeinated Toucan | Burst 1 | 3 |
| 22:00:03 | Sneaky Hummingbird | Burst 1 | 6 |
| 22:02:05 | Chill Jaguar | Burst 2 needed more environments | 2 |
| 22:02:05 | Sneaky Llama, first one | Burst 2 | 2 |
| 22:02:05 | Sneaky Llama, second one | Burst 2 | 2 |

## Step 1. Change a setting, get a cold start

**21:29.** We gave the function a new IAM role and called it once, with `?name=RoleCheck`.

The response said `COLD start`, from "Dancing Hummingbird", invocation 1.

Changing a function's settings makes Lambda retire every running environment. The next request has to wait for a new one. That wait is the cold start. The log line for this call shows `Init Duration: 37.82 ms`, which is the time Lambda spent starting Go and running the code outside the handler.

## Step 2. Upload new code, get another cold start

**21:52 and 21:54.** We ran `deploy.ps1` twice. Each run uploads the code and makes one test call.

Both calls were cold starts: "Dancing Poison Dart Frog" for the first upload, "Turbo Spectacled Bear" for the second.

A code upload retires the old environments, the same way a settings change does. "Dancing Hummingbird" from step 1 never served another request.

## Step 3. Open the URL in a browser

**21:58.** We opened the Function URL in a browser and refreshed it twice.

The diary showed `WARM start` from "Turbo Spectacled Bear", the same environment as in step 2. Its counter went 2, 4, 6, which looks like it skipped numbers.

The logs show why. Each page load produced two requests about 140 ms apart:

| Time | Invocation | What the browser asked for |
|---|---|---|
| 21:58:11.549 | 2 | the page |
| 21:58:11.688 | 3 | `/favicon.ico`, the tab icon |
| 21:58:22.061 | 4 | the page |
| 21:58:22.197 | 5 | `/favicon.ico` |
| 21:58:24.613 | 6 | the page |
| 21:58:24.751 | 7 | `/favicon.ico` |

Browsers ask every website for a tab icon. Each of those requests ran the function and added 1 to the counter. The function now answers `/favicon.ico` with an empty response before it counts, so one page load adds 1. Lambda still runs and bills the favicon request.

This step also shows reuse. "Turbo Spectacled Bear" kept its name, its counter, and its guestbook in `/tmp` between requests, because nothing had retired it.

## Step 4. Burst 1: 20 requests at once, 10 refused

**22:00:03.** We sent 20 requests at the same moment from PowerShell.

10 requests succeeded. The other 10 got HTTP 429, "Too Many Requests".

The project allows at most 10 requests to run at the same time across all its functions. That limit is called concurrency. Lambda refused everything above it.

The 10 successful requests went to 6 environments:

- "Turbo Spectacled Bear" was already warm. It served 5 requests back to back, invocations 8 to 12, about 20 ms apart.
- Lambda started 5 new environments for the other 5 requests. Each of those requests was a cold start.

One environment handles one request at a time. Lambda scales by starting more environments, not by sending more requests to one environment.

## Step 5. Another browser visit lands somewhere else

**22:00:14 and 22:01:55.** We loaded the page in the browser two more times.

This time "Sneaky Hummingbird" answered, one of the environments from burst 1. Its counter went 2, then 4, again because of the favicon requests.

When several environments are warm, Lambda can send a request to any of them. You don't choose which one.

## Step 6. Burst 2: 20 requests, all succeed

**22:02:05.** We sent 20 requests at once again.

All 20 succeeded. 6 warm environments from earlier served most of them, and their counters continued. "Turbo Spectacled Bear" went 13, 14, 15. Lambda started 3 new environments: "Chill Jaguar" and two environments both named "Sneaky Llama".

That made 9 environments in use, under the limit of 10, so nothing was refused. The two "Sneaky Llama" environments show that the name is random and can repeat. The log stream name is the real ID. Each environment writes to its own stream:

| Time | Visitor | Environment | Invocation | Log stream ends in |
|---|---|---|---|---|
| 22:02:05.756 | bot1 | Sneaky Llama | 1 | `47f0641c` |
| 22:02:05.756 | bot10 | Sneaky Llama | 1 | `5d6ba8c6` |
| 22:02:06.046 | bot14 | Sneaky Llama | 2 | `47f0641c` |
| 22:02:06.054 | bot16 | Sneaky Llama | 2 | `5d6ba8c6` |

## What the numbers say

- **Cold starts were short.** All 11 cold starts had an Init Duration between 37 and 58 ms. A small Go program starts fast. Bigger programs, and languages with heavier runtimes, take longer.
- **Cold means invocation 1.** In every log stream, `cold: true` appears only on invocation 1.
- **Retiring is all or nothing.** Any code upload or settings change retired every environment at once.
- **The limit is real.** Burst 1 hit the limit of 10 concurrent requests and was refused. Burst 2 found 6 environments already warm, started 3 more, and stayed under the limit.

## See your own run

Open CloudWatch Logs Insights on your function's log group and run this query:

```
fields @timestamp, container, cold, invocation, visitor, @logStream
| filter event = "visit"
| sort @timestamp asc
```

Logs can take a few seconds to arrive. If a request seems to be missing, run the query again.
