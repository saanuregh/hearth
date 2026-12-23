package fake

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
)

var artSizes = []int{640, 300, 64}

func artJSON(of string) []object {
	h := fnv.New32a()
	h.Write([]byte(of))
	all := []object{}
	for _, size := range artSizes {
		all = append(all, object{"url": fmt.Sprintf("https://i.scdn.co/image/%08x-%d", h.Sum32(), size), "width": size, "height": size})
	}
	return all
}

// answerArt paints a picture whose colours follow from its name, so every album looks different and always the same.
func (s *Services) answerArt(r request) *http.Response {
	var name uint32
	var size int
	if n, _ := fmt.Sscanf(r.URL.Path, "/image/%08x-%d", &name, &size); n != 2 || size < 1 || size > artSizes[0] {
		return reply(http.StatusNotFound, nil)
	}
	from := color.RGBA{uint8(name>>24)/2 + 96, uint8(name>>16)/2 + 32, uint8(name>>8)/2 + 64, 255}
	to := color.RGBA{uint8(name)/3 + 16, uint8(name>>8)/3 + 16, uint8(name>>16)/3 + 48, 255}
	picture := image.NewRGBA(image.Rect(0, 0, size, size))
	mix := func(a, b uint8, part int) uint8 { return uint8((int(a)*(2*size-part) + int(b)*part) / (2 * size)) }
	for y := range size {
		for x := range size {
			picture.SetRGBA(x, y, color.RGBA{mix(from.R, to.R, x+y), mix(from.G, to.G, x+y), mix(from.B, to.B, x+y), 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, nil); err != nil {
		return reply(http.StatusInternalServerError, nil)
	}
	answer := reply(http.StatusOK, out.Bytes())
	answer.Header.Set("Content-Type", "image/jpeg")
	return answer
}
