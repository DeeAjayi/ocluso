# Collecting ocluso's activity log

Tell the people whose laptops these are. They can always see it: `ocluso log --to`, `ocluso doctor`,
`ocluso policy` and the app's Activity page.

## What arrives

One JSON object per line, up to 500 lines per request (`Content-Type: application/x-ndjson`, `Authorization:
Bearer TOKEN`). Answer 2xx once the lines are stored. Anything else means "try again later", and
redirects are not followed. The rest of your answer is ignored.

```json
{"device":"5f2c…","seq":41,"time":"2026-12-07T09:00:00Z","event":"access","actor":"claude-code","via":"shim","tokens":["GITHUB_TOKEN"]}
{"device":"5f2c…","seq":42,"time":"2026-12-07T09:00:02Z","event":"end","actor":"claude-code","via":"shim","tokens":["GITHUB_TOKEN"],"result":"exit 0"}
```

| What you see | What it means |
|---|---|
| A number comes twice with the same text | A retry. Keep one |
| A number comes twice with different text | Keep both. The laptop was set back to an earlier state, for example a virtual machine |
| A number is missing | The line was lost, or somebody removed it |
| `event: heartbeat` | Sent on every day ocluso is used. `dropped`: lines given up because the queue was full. `removed`: lines of the last 24 hours missing from the local log, by the system log's copy |
| `event: device` | A new id, with the one from `before` if known: a new laptop, a restored backup or a deleted queue |
| `event: log-to`, `result: off` | The user switched sending off |
| `seq: 0` | The test when somebody switches it on |

To know which laptop an id belongs to, collect `ocluso log --to --json` with your device management. Run
`ocluso log --to --send` daily from there too, as the user, if you want a sign of life from laptops where
nobody types ocluso commands.

## Example receiver

[log-receiver/main.go](log-receiver/main.go) is about 70 lines of Go without dependencies. It adds lines to one file per
device and prints gaps and silent devices. It forgets both when it restarts. Put the files where nobody can change
them later, for example in an S3 bucket with Object Lock. ocluso has no `s3://` of its own: one object per
batch and a key on every laptop would be costly and hard to keep write-only.

## Reading the file instead

A collector that is on the laptop anyway can read `~/.config/ocluso/audit.log`. That file has more than is ever
sent: whole commands. Known keys are hidden in them, but a key in an unusual format that somebody typed may not be. It
has no device ids and numbers. It must run as that user or as root, because nobody else may read the file. These
settings follow the products' documentation and were not tried with the products.

Vector:

```toml
[sources.ocluso]
type = "file"
include = ["/Users/*/.config/ocluso/audit.log", "/home/*/.config/ocluso/audit.log"]

[transforms.ocluso_json]
type = "remap"
inputs = ["ocluso"]
source = ". = parse_json!(.message)"

[sinks.out]
type = "http"
inputs = ["ocluso_json"]
uri = "https://logs.example.com/ocluso"
encoding.codec = "json"
framing.method = "newline_delimited"
```

Datadog Agent, with `logs_enabled: true` in `datadog.yaml`, as `conf.d/ocluso.d/conf.yaml`:

```yaml
logs:
  - type: file
    path: /Users/*/.config/ocluso/audit.log
    service: ocluso
    source: ocluso
```
