# calametra-sdk-go

Zero-cgo pure Go SDK (`linux/amd64` Plan 9 `VMCALL`) for deterministic simulation on the Calametra System Runtime.

## Install

```bash
go get github.com/calametra/calametra-sdk-go@v0.3.2
```

Build guest binaries with `CGO_ENABLED=0 GOOS=linux GOARCH=amd64`. For laptop unit tests outside VMX, pass `-tags calametra_local` or set `CALAMETRA_SDK_LOCAL_STUB=1`.

## Usage

```go
import calametra "github.com/calametra/calametra-sdk-go"

calametra.SetupComplete(0)
sample := calametra.RandU64()
calametra.AssertAlwaysNamed("relay_open_after_cancel", stateOk, sample)
calametra.AssertSometimesNamed("failover_happened", failoverOk, 1)
calametra.AssertReachableNamed("relay_close_path", 0)
calametra.MetricNamed("bus_latency_us", latencyUs)
calametra.Finish(0)
```

Reusable Raft and storage/filesystem crash-recovery oracles are available in `github.com/calametra/calametra-sdk-go/oracles/raft` and `github.com/calametra/calametra-sdk-go/oracles/storage`.

## Documentation

Full guide and ABI reference: https://docs.calametra.com/guides/sdk-walkthrough/

## License

MIT
