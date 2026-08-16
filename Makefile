BINARY := router

.PHONY: build test vet fmt run route clean

build:
	go build -o $(BINARY) ./cmd/router

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

# make run  (needs ANTHROPIC_API_KEY in the environment)
run: build
	./$(BINARY) serve

# make route P="your prompt here"
route: build
	./$(BINARY) route "$(P)"

clean:
	rm -f $(BINARY) $(BINARY).exe
