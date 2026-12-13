.PHONY: clean install demo
dist/dstask: clean
	go build -o dist/dstask cmd/dstask/main.go
	go build -o dist/dstask-import cmd/dstask-import/main.go

clean:
	rm -rf dist

install:
	cp dist/dstask /usr/local/bin
	cp dist/dstask-import /usr/local/bin

test:
	go test -v ./...
	./integrationtest.sh | cat  # cat -- no tty, no confirmations

lint:
	golangci-lint run

update_deps:
	go get

# Regenerate the committed asciinema recording (etc/demo.cast) from
# the scripted demo in etc/demo.sh. Requires asciinema on PATH
# (e.g. pip install asciinema). Play it back with:
#   asciinema play etc/demo.cast
demo:
	@command -v asciinema >/dev/null 2>&1 || { echo "demo: asciinema not found on PATH (try: pip install asciinema)"; exit 1; }
	mkdir -p dist
	go build -o dist/dstask cmd/dstask/main.go
	DSTASK_BIN=dist/dstask asciinema rec --overwrite -y --cols 100 --rows 30 -t "dstask demo" -c "./etc/demo.sh" etc/demo.cast
