package main

import (
	"bytes"
	"io/ioutil"
	"net/http"
	"os"
)

func main() {
	if len(os.Args) < 3 {
		os.Exit(2)
	}
	in := os.Args[1]
	out := os.Args[2]
	data, err := os.ReadFile(in)
	if err != nil {
		panic(err)
	}
	req, err := http.NewRequest("POST", "https://kroki.io/mermaid/png", bytes.NewReader(data))
	if err != nil {
		panic(err)
	}
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := ioutil.ReadAll(resp.Body)
		os.Stderr.Write(b)
		os.Exit(1)
	}
	outData, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		panic(err)
	}
	err = os.WriteFile(out, outData, 0644)
	if err != nil {
		panic(err)
	}
}
