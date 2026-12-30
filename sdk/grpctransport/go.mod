module github.com/opendecree/decree/sdk/grpctransport

go 1.25.0

require (
	github.com/opendecree/decree/api v0.12.0-alpha.5
	github.com/opendecree/decree/sdk/adminclient v0.12.0-alpha.5
	github.com/opendecree/decree/sdk/configclient v0.12.0-alpha.5
	github.com/opendecree/decree/sdk/configwatcher v0.12.0-alpha.5
	google.golang.org/grpc v1.83.2
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/grpc-ecosystem/grpc-gateway/v2 v2.30.0 // indirect
	github.com/opendecree/decree/sdk/retry v0.12.0-alpha.5 // indirect
	golang.org/x/net v0.58.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20260803160001-6ac0973c030d // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20260803160001-6ac0973c030d // indirect
)

replace github.com/opendecree/decree/api => ../../api

replace github.com/opendecree/decree/sdk/retry => ../retry

replace github.com/opendecree/decree/sdk/configclient => ../configclient

replace github.com/opendecree/decree/sdk/adminclient => ../adminclient

replace github.com/opendecree/decree/sdk/configwatcher => ../configwatcher
