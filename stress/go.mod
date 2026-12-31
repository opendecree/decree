module github.com/opendecree/decree/stress

go 1.26.0

replace github.com/opendecree/decree/api => ../api

replace github.com/opendecree/decree/sdk/adminclient => ../sdk/adminclient

replace github.com/opendecree/decree/sdk/configclient => ../sdk/configclient

replace github.com/opendecree/decree/sdk/grpctransport => ../sdk/grpctransport

replace github.com/opendecree/decree/sdk/configwatcher => ../sdk/configwatcher

require (
	github.com/opendecree/decree/sdk/adminclient v0.12.0-alpha.6
	github.com/opendecree/decree/sdk/configclient v0.12.0-alpha.6
	github.com/opendecree/decree/sdk/grpctransport v0.12.0-alpha.6
	github.com/stretchr/testify v1.12.1
	google.golang.org/grpc v1.86.0
)

require (
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.35.0 // indirect
	github.com/opendecree/decree/api v0.12.0-alpha.6 // indirect
	github.com/opendecree/decree/sdk/configwatcher v0.12.0-alpha.6 // indirect
	github.com/opendecree/decree/sdk/retry v0.12.0-alpha.6 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261214173527-5f09e1c32006 // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261208174415-ec42e8b014cb // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/opendecree/decree/sdk/retry => ../sdk/retry
