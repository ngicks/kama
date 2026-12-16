// Package circle holds a variant of a tagged enum of another package.
package circle

import (
	"fmt"
	"io"
)

// Circle is a circle. Only a pointer to a Circle draws.
type Circle struct {
	Radius float64 `json:"radius" xml:"radius"`
}

// Draw writes the radius of c, scaled.
func (c *Circle) Draw(w io.Writer, scale ...float64) {
	r := c.Radius
	for _, f := range scale {
		r *= f
	}

	fmt.Fprintf(w, "circle %g", r)
}
