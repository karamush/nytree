.PHONY: build run test vet clean

build:
	go build -o newyear-tree .

run: build
	./newyear-tree

test:
	go test ./...

vet:
	go vet ./...

clean:
	rm -f newyear-tree
