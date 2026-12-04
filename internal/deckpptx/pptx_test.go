package deckpptx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteBuildsOnePictureSlidePerImage(t *testing.T) {
	dir := t.TempDir()
	var images []string
	for _, name := range []string{"slide-1.png", "slide-2.png"} {
		var data bytes.Buffer
		if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 3))); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		images = append(images, path)
	}
	target := filepath.Join(dir, "Deck.pptx")
	if err := Write(images, "Tom & Jerry", target); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.OpenReader(target)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	contents := map[string]string{}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(r)
		r.Close()
		contents[file.Name] = string(data)
		// Every XML part must be well formed, or PowerPoint refuses the whole file.
		if strings.HasSuffix(file.Name, ".xml") || strings.HasSuffix(file.Name, ".rels") {
			decoder := xml.NewDecoder(bytes.NewReader(data))
			for {
				if _, err := decoder.Token(); err == io.EOF {
					break
				} else if err != nil {
					t.Fatalf("%s: %v", file.Name, err)
				}
			}
		}
	}
	for _, name := range []string{"[Content_Types].xml", "ppt/presentation.xml", "ppt/theme/theme1.xml", "ppt/slides/slide2.xml", "ppt/media/image2.png", "ppt/slides/_rels/slide1.xml.rels"} {
		if _, ok := contents[name]; !ok {
			t.Fatalf("missing %s", name)
		}
	}
	if strings.Count(contents["ppt/presentation.xml"], "<p:sldId ") != 2 {
		t.Fatal("presentation does not list both slides")
	}
	if !strings.Contains(contents["docProps/core.xml"], "Tom &amp; Jerry") {
		t.Fatal("title not escaped")
	}
	if err := Write(nil, "Empty", target); err == nil {
		t.Fatal("wrote a deck without slides")
	}
}
