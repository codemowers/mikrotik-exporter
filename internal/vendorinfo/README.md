# MAC vendor data

`manuf` is the Wireshark-generated MAC address registry downloaded from
https://www.wireshark.org/download/automated/data/manuf on 2026-12-10.
Its header records the generating TShark version and canonical source URL.
This preserves the previous exporter's Wireshark vendor lookup, including
24-, 28-, and 36-bit allocations. A QEMU/KVM prefix override is applied in Go,
as in the Python image.

The snapshot is embedded at build time; probes never fetch vendor data.
To update it, download the source URL to `internal/vendorinfo/manuf` and run
`go test ./internal/vendorinfo`. Review vendor-name changes before committing,
because they affect the `vendor` label on `bridge_host_info`.
