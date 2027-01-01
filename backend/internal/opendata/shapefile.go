package opendata

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"path"
	"strings"
)

// shapefile reads a zipped shapefile: each place is put in the middle of its
// shape. f returns false for the rows to leave out.
func shapefile(f func(row) (Place, bool)) func([]byte) ([]Place, error) {
	return func(b []byte) ([]Place, error) {
		z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return nil, err
		}
		parts := map[string][]byte{}
		for _, file := range z.File {
			if ext := strings.ToLower(path.Ext(file.Name)); ext == ".shp" || ext == ".dbf" {
				if parts[ext], err = content(file); err != nil {
					return nil, err
				}
			}
		}
		shapes, err := shapes(parts[".shp"])
		if err != nil {
			return nil, err
		}
		rows, err := dbf(parts[".dbf"])
		if err != nil {
			return nil, err
		}
		if len(rows) != len(shapes) {
			return nil, fmt.Errorf("%d shapes and %d rows", len(shapes), len(rows))
		}
		var out []Place
		for i, r := range rows {
			if r == nil {
				continue
			}
			if p, ok := f(r); ok {
				p.X, p.Y = centre(shapes[i])
				out = append(out, p)
			}
		}
		return out, nil
	}
}

func content(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err == nil && len(b) > maxSize {
		err = errors.New("file too large")
	}
	return b, err
}

var errShort = errors.New("shapefile cut short")

// shapes are the points of every record of a .shp file, without the repeated
// last one of an area.
func shapes(b []byte) ([][][2]float64, error) {
	if len(b) < 100 {
		return nil, errShort
	}
	var out [][][2]float64
	for b = b[100:]; len(b) >= 8; {
		size := int(binary.BigEndian.Uint32(b[4:])) * 2
		if size < 4 || size > len(b)-8 {
			return nil, errShort
		}
		rec := b[8 : 8+size]
		b = b[8+size:]
		// The variants with Z and M have the same X and Y in the same place.
		kind, first, n := binary.LittleEndian.Uint32(rec)%10, 0, 0
		switch kind {
		case 1: // point
			first, n = 4, 1
		case 8: // points
			if len(rec) < 40 {
				return nil, errShort
			}
			first, n = 40, int(binary.LittleEndian.Uint32(rec[36:]))
		case 3, 5: // line, area
			if len(rec) < 44 {
				return nil, errShort
			}
			first, n = 44+4*int(binary.LittleEndian.Uint32(rec[36:])), int(binary.LittleEndian.Uint32(rec[40:]))
		}
		if first > len(rec) || n > (len(rec)-first)/16 {
			return nil, errShort
		}
		points := make([][2]float64, n)
		for i := range points {
			at := rec[first+16*i:]
			points[i] = [2]float64{math.Float64frombits(binary.LittleEndian.Uint64(at)), math.Float64frombits(binary.LittleEndian.Uint64(at[8:]))}
		}
		if n > 3 && points[0] == points[n-1] {
			points = points[:n-1]
		}
		out = append(out, points)
	}
	return out, nil
}

// dbf reads the table of a shapefile, with the names of the columns in lower
// case. A deleted row is nil.
func dbf(b []byte) ([]row, error) {
	if len(b) < 32 {
		return nil, errShort
	}
	count, head, size := int(binary.LittleEndian.Uint32(b[4:])), int(binary.LittleEndian.Uint16(b[8:])), int(binary.LittleEndian.Uint16(b[10:]))
	if head > len(b) || size < 1 || count > (len(b)-head)/size {
		return nil, errShort
	}
	type column struct {
		name     string
		from, to int
	}
	var columns []column
	at := 1 // after the mark of the deleted rows
	for d := b[32:head]; len(d) >= 32 && d[0] != '\r'; d = d[32:] {
		name, _, _ := bytes.Cut(d[:11], []byte{0})
		columns = append(columns, column{strings.ToLower(string(name)), at, at + int(d[16])})
		at += int(d[16])
	}
	if at > size {
		return nil, errShort
	}
	rows := make([]row, count)
	for i := range rows {
		line := b[head+i*size:][:size]
		if line[0] == '*' {
			continue
		}
		rows[i] = row{}
		for _, c := range columns {
			rows[i][c.name] = string(utf8Text(line[c.from:c.to]))
		}
	}
	return rows, nil
}
