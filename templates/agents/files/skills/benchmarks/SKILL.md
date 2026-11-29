---
name: benchmarks
description:
  Measure performance with the repository's benchmarks, covering Go testing.B with b.Loop, repeated runs compared with
  benchstat against the base commit, stated bounds for benchmark outcomes, and reporting the comparison as evidence. Use
  when an engineering agent's slice covers a benchmark outcome, touches a hot or measured path, adds a cache, a query or
  a loop over large data, or a reviewer asks whether a change is slower.
---

# Benchmarks

A `benchmark` outcome in `intent.md` states a bound, such as "under 2 s for a year of invoices". Your slice proves it
with a benchmark. When a slice touches a path the repository already benchmarks, show that it did not get slower.

## Writing one (Go)

```go
func BenchmarkExportYear(b *testing.B) {
    invoices := fixtureYear(b) // setup outside the loop
    b.ReportAllocs()
    for b.Loop() {
        if _, err := exportZIP(io.Discard, invoices); err != nil {
            b.Fatal(err)
        }
    }
}
```

- Put setup outside the measured loop. `b.Loop()` keeps it out of the timing.
- Use realistic sizes, taken from the outcome's text or from production shape, not toy inputs. Add sub-benchmarks
  (`b.Run`) for the sizes that matter.
- Report allocations. Memory is often the regression.
- Keep benchmarks deterministic: fixed seeds and no network.

For other languages, use the benchmark harness the repository already has, with the same rules.

## Comparing

Benchmarks are noisy, so never compare single runs:

```sh
go test -run '^$' -bench 'BenchmarkExportYear' -count 10 ./internal/export/ > new.txt
# the same at the base commit, into old.txt
benchstat old.txt new.txt
```

- Run old and new on the same machine, back to back.
- Read the delta with its confidence interval. A change within the noise (benchstat prints `~`) is no change.
- A regression on a measured path needs a reason the outcome accepts. Otherwise it is a finding to fix.

## Evidence

In your slice report, give the benchmark name, the bound from the outcome, the measured result with its variation, and
the benchstat comparison against the base commit. The reviewers grade the `benchmark` outcome from that.
