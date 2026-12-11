module github.com/kiff/cloud/web

go 1.26.0

toolchain go1.26.12

require github.com/a-h/templ v0.3.819

require (
	github.com/clerk/clerk-sdk-go/v2 v2.6.0
	github.com/gomarkdown/markdown v0.0.0-20260417124207-7d523f7318df
	github.com/kiff/kiff-studio v0.2.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/go-jose/go-jose/v3 v3.0.5 // indirect
	github.com/kiff/cloud/contract v0.0.0
	golang.org/x/crypto v0.58.0 // indirect
)

replace github.com/kiff/cloud/contract => ../contract
