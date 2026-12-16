module srdashboard

go 1.26.1

require (
	github.com/beevik/etree v1.4.1
	github.com/go-sql-driver/mysql v1.10.2
	github.com/gorilla/websocket v1.5.3
	github.com/pdfcpu/pdfcpu v0.11.1
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	github.com/tetratelabs/wazero v1.9.0
	github.com/zandercodes/gowinrt v1.1.0
	golang.org/x/text v0.34.0
	srdashboard/scattfile v0.0.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.2.0 // indirect
	github.com/hhrutter/lzw v1.0.0 // indirect
	github.com/hhrutter/pkcs7 v0.2.0 // indirect
	github.com/hhrutter/tiff v1.0.2 // indirect
	github.com/mattn/go-runewidth v0.0.19 // indirect
	github.com/pkg/errors v0.9.1 // indirect
	golang.org/x/crypto v0.43.0 // indirect
	golang.org/x/image v0.32.0 // indirect
	golang.org/x/sys v0.42.0 // indirect
	gopkg.in/yaml.v2 v2.4.0 // indirect
)

replace srdashboard/scattfile => ./scattfile
