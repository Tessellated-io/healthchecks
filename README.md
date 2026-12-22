<div align="center">
<p style="font-size:24px; font-weight: bold;">Healthchecks</p>
<p>
      <img alt="Tessellated Logo" src="media/tessellated-logo.png" />
<small>Software by <a href="https://tessellated.io" target="_blank"> Tessellated // tessellated.io</a></small>
</p>
</div>

---

`healthchecks` is a light and convenient wrapper around the [healthchecks.io API](https://healthchecks.io) which monitors deadman's switches
within our infrastructure and services. 

## Usage 

```shell
go get github.com/tessellated-io/healthchecks
```

Import `github.com/tessellated-io/healthchecks` as `healthchecks`. If you used
the previous `/health` package, drop that suffix from the import path. Pass
durations such as `5*time.Minute` and `time.Minute` to `NewHealthClient` and a
context to each request.
