package main

import (
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"strings"
)

const (
	OutW, OutH = 1920, 1080
	CharW, CharH = 8, 8
	Cols, Rows = OutW / CharW, OutH / CharH
	InFrameSize = Cols * Rows * 3
	OutFrameSize = OutW * OutH * 3
)

var glyphs = [10][8]uint8{
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}, // ' '
	{0x00, 0x00, 0x00, 0x00, 0x00, 0x18, 0x18, 0x00}, // '.'
	{0x00, 0x18, 0x18, 0x00, 0x00, 0x18, 0x18, 0x00}, // ':'
	{0x00, 0x00, 0x00, 0x7E, 0x00, 0x00, 0x00, 0x00}, // '-'
	{0x00, 0x00, 0x7E, 0x00, 0x7E, 0x00, 0x00, 0x00}, // '='
	{0x00, 0x18, 0x18, 0x7E, 0x18, 0x18, 0x00, 0x00}, // '+'
	{0x00, 0x5A, 0x3C, 0x7E, 0x3C, 0x5A, 0x00, 0x00}, // '*'
	{0x24, 0x24, 0xFF, 0x24, 0x24, 0xFF, 0x24, 0x24}, // '#'
	{0x62, 0x64, 0x08, 0x10, 0x26, 0x46, 0x00, 0x00}, // '%'
	{0x3C, 0x66, 0x6E, 0x6E, 0x60, 0x62, 0x3C, 0x00}, // '@'
}

func resolveSource(input string) (string, error){
	if !strings.HasPrefix(input, "http://") && !strings.HasPrefix(input, "https://"){
		return input, nil
	}
	cmd := exec.Command("yt-dlp",
		"-g",
		"-f", "bestvideo[height<=360]/best[height<=360]/best",
		input,
	)

	out, err := cmd.Output()
	if err != nil{
		return input, nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")

	return lines[0], nil
}

func RenderFrame(in, out []byte, workers int){
	var wg sync.WaitGroup
	rowsPerWorker := (Rows + workers - 1) / workers
	numGlyphs := len(glyphs) - 1
	for w := 0; w < workers; w++ {
		startRow := w * rowsPerWorker
		endRow := startRow + rowsPerWorker
		if endRow > Rows {
			endRow = Rows
		}
		if startRow >= endRow {
			break
		}
		wg.Add(1)
		go func(rStart, rEnd int){
			defer wg.Done()
			for r := rStart; r < rEnd; r++ {
				inRowOffset := r * Cols * 3
				for c := 0; c < Cols; c++ {
					inIdx := inRowOffset + c*3
					R, G, B := in[inIdx], in[inIdx+1], in[inIdx+2]	
					luma := (77*int(R) + 150*int(G) + 29*int(B)) >> 8
					gIdx := (luma * numGlyphs) / 255
					glyph := &glyphs[gIdx]
					baseY := r * CharH
					baseX := c * CharW
					for gy := 0; gy < CharH; gy++ {
						rowBits := glyph[gy]
						outRowOffset := ((baseY + gy) * OutW + baseX) * 3 
						for gx := 0; gx < CharW; gx++ {
							pIdx := outRowOffset + gx*3
							if (rowBits & (0x80 >> gx) ) != 0 {
								out[pIdx] = R
								out[pIdx+1] = G
								out[pIdx+2] = B
							} else{
								out[pIdx] = 0
								out[pIdx+1] = 0
								out[pIdx+2] = 0
							}
						}
					}
				}
			}
		}(startRow, endRow)
	}
	wg.Wait()
}

func main(){
	if len(os.Args) < 3 {
		log.Fatalf("Usage: %s <input_file> <output_file>", os.Args[0])
	}
	inputArg, outputFile := os.Args[1], os.Args[2]
	sourceURL, err := resolveSource(inputArg)
	if err != nil{
		log.Fatal(err)
	}
	decArgs := []string{}
	if strings.HasPrefix(sourceURL, "http://") || strings.HasPrefix(sourceURL, "https://") {
		decArgs = append(decArgs,
			"-reconnect", "1",
			"-reconnect_streamed", "1",
			"-reconnect_delay_max", "2",
		)
	}
	decArgs = append(decArgs, "-i", sourceURL, "-vf", "fps=60, scale=240:135:flags=area", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	
	
	decCmd := exec.Command("ffmpeg", decArgs...
	)
	decOut, err := decCmd.StdoutPipe()
	if err != nil{
		log.Fatal(err)
	}
	encCmd := exec.Command(
		"ffmpeg",
		"-y",
		"-f", "rawvideo",
		"-pix_fmt", "rgb24",
		"-s", "1920x1080",
		"-r", "60",
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		outputFile,
	)
	encIn, err := encCmd.StdinPipe()
	if err != nil{
		log.Fatal(err)
	}
	if err := decCmd.Start(); err != nil{
		log.Fatal(err)
	}
	if err := encCmd.Start(); err != nil{
		log.Fatal(err)
	}
	inBuf := make([]byte, InFrameSize)
	outBuf := make([]byte, OutFrameSize)
	workers := runtime.NumCPU()

	for {
		_, err := io.ReadFull(decOut, inBuf)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		RenderFrame(inBuf, outBuf, workers)
		if _, err := encIn.Write(outBuf); err != nil {
			log.Fatal(err)
		}
	}
	encIn.Close()
	decCmd.Wait()
	encCmd.Wait()
}