// Package deckpptx writes a 16:9 PowerPoint file with one full-slide picture per slide.
// Slides are HTML, so each one is drawn as an image; its text cannot be edited in PowerPoint.
package deckpptx

import (
	"archive/zip"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
)

// 16:9 at PowerPoint's default widescreen size, in English Metric Units.
const (
	slideWidth  = 12192000
	slideHeight = 6858000
)

const (
	namespaces   = `xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"`
	relationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	header       = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	emptyTree    = `<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`
)

// Write saves the PNG images, in order, as the slides of a presentation titled title at path.
func Write(images []string, title, path string) error {
	if len(images) == 0 {
		return errors.New("The deck has no slides yet.")
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".orchestra-*.pptx")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	archive := zip.NewWriter(temp)
	if err = parts(archive, images, title); err == nil {
		err = archive.Close()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func parts(archive *zip.Writer, images []string, title string) error {
	var types, slideIDs, slideRels strings.Builder
	for i := range images {
		n := i + 1
		fmt.Fprintf(&types, `<Override PartName="/ppt/slides/slide%d.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slide+xml"/>`, n)
		fmt.Fprintf(&slideIDs, `<p:sldId id="%d" r:id="rId%d"/>`, 255+n, n+2)
		fmt.Fprintf(&slideRels, `<Relationship Id="rId%d" Type="%sslide" Target="slides/slide%d.xml"/>`, n+2, relationship, n)
	}
	files := map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Default Extension="png" ContentType="image/png"/>` +
			`<Override PartName="/ppt/presentation.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"/>` +
			`<Override PartName="/ppt/slideMasters/slideMaster1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideMaster+xml"/>` +
			`<Override PartName="/ppt/slideLayouts/slideLayout1.xml" ContentType="application/vnd.openxmlformats-officedocument.presentationml.slideLayout+xml"/>` +
			`<Override PartName="/ppt/theme/theme1.xml" ContentType="application/vnd.openxmlformats-officedocument.theme+xml"/>` +
			`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
			`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
			types.String() + `</Types>`,
		"_rels/.rels": rels(
			`<Relationship Id="rId1" Type="`+relationship+`officeDocument" Target="ppt/presentation.xml"/>`+
				`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>`+
				`<Relationship Id="rId3" Type="`+relationship+`extended-properties" Target="docProps/app.xml"/>`),
		"docProps/core.xml": `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/">` +
			`<dc:title>` + html.EscapeString(title) + `</dc:title></cp:coreProperties>`,
		"docProps/app.xml": fmt.Sprintf(`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>Orchestra</Application><Slides>%d</Slides></Properties>`, len(images)),
		"ppt/presentation.xml": `<p:presentation ` + namespaces + `>` +
			`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>` +
			`<p:sldIdLst>` + slideIDs.String() + `</p:sldIdLst>` +
			fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/>`, slideWidth, slideHeight) +
			`</p:presentation>`,
		"ppt/_rels/presentation.xml.rels": rels(
			`<Relationship Id="rId1" Type="` + relationship + `slideMaster" Target="slideMasters/slideMaster1.xml"/>` +
				`<Relationship Id="rId2" Type="` + relationship + `theme" Target="theme/theme1.xml"/>` + slideRels.String()),
		"ppt/slideMasters/slideMaster1.xml": `<p:sldMaster ` + namespaces + `><p:cSld><p:spTree>` + emptyTree + `</p:spTree></p:cSld>` +
			`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>` +
			`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": rels(
			`<Relationship Id="rId1" Type="` + relationship + `slideLayout" Target="../slideLayouts/slideLayout1.xml"/>` +
				`<Relationship Id="rId2" Type="` + relationship + `theme" Target="../theme/theme1.xml"/>`),
		"ppt/slideLayouts/slideLayout1.xml": `<p:sldLayout ` + namespaces + ` type="blank" preserve="1"><p:cSld name="Blank"><p:spTree>` + emptyTree +
			`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": rels(
			`<Relationship Id="rId1" Type="` + relationship + `slideMaster" Target="../slideMasters/slideMaster1.xml"/>`),
		"ppt/theme/theme1.xml": theme,
	}
	for name, content := range files {
		if err := add(archive, name, []byte(header+content)); err != nil {
			return err
		}
	}
	for i, image := range images {
		n := i + 1
		data, err := os.ReadFile(image)
		if err != nil {
			return err
		}
		slide := `<p:sld ` + namespaces + `><p:cSld><p:spTree>` + emptyTree +
			fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="2" name="Slide %d"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr>`, n) +
			`<p:blipFill><a:blip r:embed="rId2"/><a:stretch><a:fillRect/></a:stretch></p:blipFill>` +
			fmt.Sprintf(`<p:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, slideWidth, slideHeight) +
			`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`
		slideFiles := map[string][]byte{
			fmt.Sprintf("ppt/slides/slide%d.xml", n): []byte(header + slide),
			fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n): []byte(header + rels(
				`<Relationship Id="rId1" Type="`+relationship+`slideLayout" Target="../slideLayouts/slideLayout1.xml"/>`+
					fmt.Sprintf(`<Relationship Id="rId2" Type="%simage" Target="../media/image%d.png"/>`, relationship, n))),
			fmt.Sprintf("ppt/media/image%d.png", n): data,
		}
		for name, content := range slideFiles {
			if err := add(archive, name, content); err != nil {
				return err
			}
		}
	}
	return nil
}

func rels(items string) string {
	return `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + items + `</Relationships>`
}

func add(archive *zip.Writer, name string, content []byte) error {
	w, err := archive.Create(name)
	if err == nil {
		_, err = w.Write(content)
	}
	return err
}

// A plain Office theme: PowerPoint requires one, even though the slides are pictures.
const theme = `<a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Orchestra"><a:themeElements>` +
	`<a:clrScheme name="Orchestra">` +
	`<a:dk1><a:srgbClr val="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1>` +
	`<a:dk2><a:srgbClr val="1F2937"/></a:dk2><a:lt2><a:srgbClr val="F3F4F6"/></a:lt2>` +
	`<a:accent1><a:srgbClr val="4472C4"/></a:accent1><a:accent2><a:srgbClr val="ED7D31"/></a:accent2>` +
	`<a:accent3><a:srgbClr val="A5A5A5"/></a:accent3><a:accent4><a:srgbClr val="FFC000"/></a:accent4>` +
	`<a:accent5><a:srgbClr val="5B9BD5"/></a:accent5><a:accent6><a:srgbClr val="70AD47"/></a:accent6>` +
	`<a:hlink><a:srgbClr val="0563C1"/></a:hlink><a:folHlink><a:srgbClr val="954F72"/></a:folHlink>` +
	`</a:clrScheme>` +
	`<a:fontScheme name="Orchestra">` +
	`<a:majorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont>` +
	`<a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont>` +
	`</a:fontScheme>` +
	`<a:fmtScheme name="Orchestra">` +
	`<a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst>` +
	`<a:lnStyleLst><a:ln w="6350"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="12700"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln><a:ln w="19050"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln></a:lnStyleLst>` +
	`<a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst>` +
	`<a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst>` +
	`</a:fmtScheme></a:themeElements></a:theme>`
