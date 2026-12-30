# Bounded offline regression selection
Unset CLOUDSIGMA_USERNAME, CLOUDSIGMA_PASSWORD, CLOUDSIGMA_TOKEN and CLOUDSIGMA_LOCATION.
With an already populated checksum-verified Go module cache:

    GOPROXY=off GOSUMDB=off TF_ACC= go test ./internal/provider ./readonly -run '^(TestOffline|TestFence)' -count=1 -v

Fixtures use synthetic inputs and in-memory HTTP transports. No Terraform CLI or cloud resource is required. Do not substitute unrestricted `go test ./...`: upstream framework unit tests can bootstrap Terraform CLI even without TF_ACC. This transport boundary is not OS-level network/process isolation.

Snapshot create/read/update/delete logging is exercised against fake HTTP, including four expected calls for create. Credential, profile and VNC coverage is bounded; Sensitive does not encrypt persisted state. The readonly test support is not unrestricted-engine deployment approval. Provider logs contain phase messages, not object fields, and the VNC password is marked sensitive. No live lifecycle or release claim.
