$ErrorActionPreference = 'Stop'
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root
$env:Path += ";$(go env GOPATH)\bin"

go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2

protoc -I proto --go_out=services/user/rpc/pb --go_opt=paths=source_relative --go-grpc_out=services/user/rpc/pb --go-grpc_opt=paths=source_relative proto/user.proto
protoc -I proto --go_out=services/product/rpc/pb --go_opt=paths=source_relative --go-grpc_out=services/product/rpc/pb --go-grpc_opt=paths=source_relative proto/product.proto
protoc -I proto --go_out=services/seckill/rpc/pb --go_opt=paths=source_relative --go-grpc_out=services/seckill/rpc/pb --go-grpc_opt=paths=source_relative proto/seckill.proto

go mod tidy
Write-Host 'FlashSale protobuf generation completed.' -ForegroundColor Green
