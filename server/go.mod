module github.com/galmasada-lab/farmexc/server

go 1.24.0

require github.com/galmasada-lab/farmexc/engine v0.0.0

require (
	github.com/lib/pq v1.12.3
	golang.org/x/crypto v0.45.0
)

require (
	golang.org/x/sys v0.38.0 // indirect
	golang.org/x/text v0.31.0 // indirect
)

replace github.com/galmasada-lab/farmexc/engine => ../engine
