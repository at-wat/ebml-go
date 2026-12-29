// Copyright 2019 The ebml-go authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package ebml

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"
	"time"
)

type successWithEOFBytesReader struct {
	buf []byte
}

func (r *successWithEOFBytesReader) Read(b []byte) (int, error) {
	if len(r.buf) == 0 {
		return 0, io.EOF
	}

	b[0] = r.buf[0]
	r.buf = r.buf[1:]
	if len(r.buf) == 1 {
		return 1, io.EOF
	}
	return 1, nil
}

func runForEachReader(t *testing.T, b []byte, fn func(t *testing.T, r func() io.Reader)) {
	t.Run("NormalReader", func(t *testing.T) {
		fn(t, func() io.Reader {
			return bytes.NewReader(b)
		})
	})
	t.Run("SuccessWithEOFReader", func(t *testing.T) {
		fn(t, func() io.Reader {
			return &successWithEOFBytesReader{buf: b}
		})
	})
}

func ExampleUnmarshal() {
	TestBinary := []byte{
		0x1a, 0x45, 0xdf, 0xa3, // EBML
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, // 0x10
		0x42, 0x82, 0x85, 0x77, 0x65, 0x62, 0x6d, 0x00, // EBMLDocType = webm
		0x42, 0x87, 0x81, 0x02, // DocTypeVersion = 2
		0x42, 0x85, 0x81, 0x02, // DocTypeReadVersion = 2
	}
	type TestEBML struct {
		Header struct {
			DocType            string `ebml:"EBMLDocType"`
			DocTypeVersion     uint64 `ebml:"EBMLDocTypeVersion"`
			DocTypeReadVersion uint64 `ebml:"EBMLDocTypeReadVersion"`
		} `ebml:"EBML"`
	}

	r := bytes.NewReader(TestBinary)

	var ret TestEBML
	if err := Unmarshal(r, &ret); err != nil {
		fmt.Printf("error: %v\n", err)
	}
	fmt.Println(ret)

	// Output: {{webm 2 2}}
}

func TestUnmarshal_MultipleUnknownSize(t *testing.T) {
	b := []byte{
		0x18, 0x53, 0x80, 0x67, // Segment
		0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0x1F, 0x43, 0xB6, 0x75, // Cluster
		0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0x42, 0x87, 0x81, 0x01,
		0x1F, 0x43, 0xB6, 0x75, // Cluster
		0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
		0x42, 0x87, 0x81, 0x02,
	}
	type Cluster struct {
		DocTypeVersion uint64 `ebml:"EBMLDocTypeVersion"`
	}
	type Segment struct {
		Cluster []Cluster `ebml:"Cluster"`
	}
	type TestEBML struct {
		Segment Segment `ebml:"Segment"`
	}
	expected := TestEBML{
		Segment: Segment{
			Cluster: []Cluster{{0x01}, {0x02}},
		},
	}

	runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
		var ret TestEBML
		if err := Unmarshal(r(), &ret); err != nil {
			t.Fatalf("Unexpected error: '%v'\n", err)
		}
		if !reflect.DeepEqual(expected, ret) {
			t.Errorf("Expected result: %v, got: %v", expected, ret)
		}
	})
}

func TestUnmarshal_MultipleUnknownSizeAtRoot(t *testing.T) {
	b := []byte{
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster (unknown size)
		0xE7, 0x81, 0x01, // Timecode = 1
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster (unknown size)
		0xE7, 0x81, 0x02, // Timecode = 2
	}
	type Cluster struct {
		Timecode uint64
	}
	type TestEBML struct {
		Cluster []Cluster
	}
	expected := TestEBML{
		Cluster: []Cluster{{0x01}, {0x02}},
	}

	runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
		var ret TestEBML
		if err := Unmarshal(r(), &ret); err != nil {
			t.Fatalf("Unexpected error: '%v'\n", err)
		}
		if !reflect.DeepEqual(expected, ret) {
			t.Errorf("Expected result: %v, got: %v", expected, ret)
		}
	})
}

func TestUnmarshal_ConcatenatedUnknownSizeSegments(t *testing.T) {
	b := []byte{
		0x1A, 0x45, 0xDF, 0xA3, 0x84, // EBML
		0x42, 0x87, 0x81, 0x02, // EBMLDocTypeVersion = 2
		0x18, 0x53, 0x80, 0x67, 0xFF, // Segment (unknown size)
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster (unknown size)
		0xE7, 0x81, 0x01, // Timecode = 1
		0x1A, 0x45, 0xDF, 0xA3, 0x84, // EBML
		0x42, 0x87, 0x81, 0x02, // EBMLDocTypeVersion = 2
		0x18, 0x53, 0x80, 0x67, 0xFF, // Segment (unknown size)
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster (unknown size)
		0xE7, 0x81, 0x02, // Timecode = 2
	}
	type Header struct {
		DocTypeVersion uint64 `ebml:"EBMLDocTypeVersion"`
	}
	type Cluster struct {
		Timecode uint64
	}
	type Segment struct {
		Cluster []Cluster
	}
	type TestEBML struct {
		Header  Header `ebml:"EBML"`
		Segment Segment
	}
	expected := TestEBML{
		Header: Header{DocTypeVersion: 2},
		Segment: Segment{
			Cluster: []Cluster{{0x01}, {0x02}},
		},
	}

	runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
		var ret TestEBML
		if err := Unmarshal(r(), &ret); err != nil {
			t.Fatalf("Unexpected error: '%v'\n", err)
		}
		if !reflect.DeepEqual(expected, ret) {
			t.Errorf("Expected result: %v, got: %v", expected, ret)
		}
	})
}

func TestUnmarshal_Convert(t *testing.T) {
	cases := map[string]struct {
		b        []byte
		expected interface{}
	}{
		"UInt64ToUInt64": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion uint64 `ebml:"EBMLDocTypeVersion"`
			}{2},
		},
		"UInt64ToUInt32": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion uint32 `ebml:"EBMLDocTypeVersion"`
			}{2},
		},
		"UInt64ToUInt16": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion uint16 `ebml:"EBMLDocTypeVersion"`
			}{2},
		},
		"UInt64ToUInt8": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion uint8 `ebml:"EBMLDocTypeVersion"`
			}{2},
		},
		"UInt64ToUInt": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion uint `ebml:"EBMLDocTypeVersion"`
			}{2},
		},
		"Int64ToInt64": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock int64 `ebml:"ReferenceBlock"`
			}{-1},
		},
		"Int64ToInt32": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock int32 `ebml:"ReferenceBlock"`
			}{-1},
		},
		"Int64ToInt16": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock int16 `ebml:"ReferenceBlock"`
			}{-1},
		},
		"Int64ToInt8": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock int8 `ebml:"ReferenceBlock"`
			}{-1},
		},
		"Int64ToInt": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock int `ebml:"ReferenceBlock"`
			}{-1},
		},
		"Float64ToFloat64": {
			[]byte{0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
			struct {
				Duration float64 `ebml:"Duration"`
			}{0.0},
		},
		"Float64ToFloat32": {
			[]byte{0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
			struct {
				Duration float32 `ebml:"Duration"`
			}{0.0},
		},
		"UInt64ToUInt64Slice": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion []uint64 `ebml:"EBMLDocTypeVersion"`
			}{[]uint64{2}},
		},
		"UInt64ToUInt32Slice": {
			[]byte{0x42, 0x87, 0x81, 0x02},
			struct {
				DocTypeVersion []uint32 `ebml:"EBMLDocTypeVersion"`
			}{[]uint32{2}},
		},
		"Int64ToInt32Slice": {
			[]byte{0xFB, 0x81, 0xFF},
			struct {
				ReferenceBlock []int32 `ebml:"ReferenceBlock"`
			}{[]int32{-1}},
		},
		"Float64ToFloat32Slice": {
			[]byte{0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
			struct {
				Duration []float32 `ebml:"Duration"`
			}{[]float32{0.0}},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			runForEachReader(t, c.b, func(t *testing.T, r func() io.Reader) {
				ret := reflect.New(reflect.ValueOf(c.expected).Type())
				if err := Unmarshal(r(), ret.Interface()); err != nil {
					t.Fatalf("Unexpected error: '%v'\n", err)
				}

				if !reflect.DeepEqual(c.expected, ret.Elem().Interface()) {
					t.Errorf("Expected convert result: %v, got %v",
						c.expected, ret.Elem().Interface())
				}
			})
		})
	}
}

func TestUnmarshal_OptionError(t *testing.T) {
	errExpected := errors.New("an error")
	err := Unmarshal(&bytes.Buffer{}, &struct{}{},
		func(*UnmarshalOptions) error {
			return errExpected
		},
	)
	if err != errExpected {
		t.Errorf("Expected error against failing UnmarshalOption: '%v', got: '%v'", errExpected, err)
	}
}

func TestUnmarshal_WithElementReadHooks(t *testing.T) {
	testBinary := []byte{
		0x18, 0x53, 0x80, 0x67, 0xa6, // Segment
		0x1c, 0x53, 0xbb, 0x6b, 0x80, // Cues (empty)
		0x16, 0x54, 0xae, 0x6b, 0x9c, // Tracks
		0xae, 0x8c, // TrackEntry[0]
		0x53, 0x6e, 0x86, 0x56, 0x69, 0x64, 0x65, 0x6f, 0x00, // Name=Video
		0xd7, 0x81, 0x01, // TrackNumber=1
		0xae, 0x8c, // TrackEntry[1]
		0x53, 0x6e, 0x86, 0x41, 0x75, 0x64, 0x69, 0x6f, 0x00, // Name=Audio
		0xd7, 0x81, 0x02, // TrackNumber=2
	}

	type TestEBML struct {
		Segment struct {
			Tracks struct {
				TrackEntry []struct {
					Name        string `ebml:"Name,omitempty"`
					TrackNumber uint64 `ebml:"TrackNumber"`
				} `ebml:"TrackEntry"`
			} `ebml:"Tracks"`
		} `ebml:"Segment"`
	}

	runForEachReader(t, testBinary, func(t *testing.T, r func() io.Reader) {
		var ret TestEBML
		m := make(map[string][]*Element)
		hook := withElementMap(m)
		if err := Unmarshal(r(), &ret, WithElementReadHooks(hook)); err != nil {
			t.Errorf("Unexpected error: '%v'", err)
		}

		// Verify positions of elements
		expected := map[string][]uint64{
			"Segment":                               {0},
			"Segment.Tracks":                        {10},
			"Segment.Tracks.TrackEntry":             {15, 29},
			"Segment.Tracks.TrackEntry.Name":        {17, 31},
			"Segment.Tracks.TrackEntry.TrackNumber": {26, 40},
		}
		posMap := elementPositionMap(m)
		if !reflect.DeepEqual(expected, posMap) {
			t.Errorf("Unexpected read hook positions, \nexpected: %v, \n     got: %v", expected, posMap)
		}
		checkTarget := "Segment.Tracks.TrackEntry.Name"
		switch {
		case len(m[checkTarget]) != 2:
			t.Fatalf("%s read hook should be called twice, but called %d times",
				checkTarget, len(m[checkTarget]))
		case m[checkTarget][0].Type != ElementName:
			t.Fatalf("ElementType of %s should be %s, got %s",
				checkTarget, ElementName, m[checkTarget][0].Type)
		}
		switch v, ok := m[checkTarget][0].Value.(string); {
		case !ok:
			t.Errorf("Invalid type of data: %T", v)
		case v != "Video":
			t.Errorf("The value should be Video, got %s", v)
		}
	})
}

func TestUnmarshal_Chan(t *testing.T) {
	testBinary := []byte{
		0x18, 0x53, 0x80, 0x67, 0x8f, // Segment
		0x16, 0x54, 0xae, 0x6b, 0x8a, // Tracks
		0xae, 0x83, // TrackEntry[0]
		0xd7, 0x81, 0x01, // TrackNumber=1
		0xae, 0x83, // TrackEntry[0]
		0xd7, 0x81, 0x02, // TrackNumber=2
	}
	type TestEBML struct {
		Segment struct {
			Tracks struct {
				TrackEntry struct {
					TrackNumber chan uint64 `ebml:"TrackNumber"`
				} `ebml:"TrackEntry"`
			} `ebml:"Tracks"`
		} `ebml:"Segment"`
	}

	runForEachReader(t, testBinary, func(t *testing.T, r func() io.Reader) {
		var ret TestEBML
		ch := make(chan uint64, 100)
		ret.Segment.Tracks.TrackEntry.TrackNumber = ch

		done := make(chan struct{})
		go func() {
			select {
			case <-time.After(5 * time.Second):
				panic("test timeout")
			case <-done:
			}
		}()
		if err := Unmarshal(r(), &ret); err != nil {
			t.Errorf("Unexpected error: '%v'", err)
		}
		close(done)
		if len(ch) != 2 {
			t.Fatalf("Element chan should be sent twice, but sent %d times", len(ch))
		}
		if v := <-ch; v != 1 {
			t.Errorf("First value should be 1, got %d", v)
		}
		if v := <-ch; v != 2 {
			t.Errorf("Second value should be 2, got %d", v)
		}
	})
}

func TestUnmarshal_Overwrite(t *testing.T) {
	// Two Tracks elements, with two TrackEntry elements in the second.
	data := []byte{
		0x16, 0x54, 0xae, 0x6b, 0x85,
		0xae, 0x83, 0xd7, 0x81, 0x01,
		0x16, 0x54, 0xae, 0x6b, 0x8a,
		0xae, 0x83, 0xd7, 0x81, 0x02,
		0xae, 0x83, 0xd7, 0x81, 0x03,
	}
	type entry struct {
		TrackNumber uint64
	}
	type tracks struct {
		TrackEntry []entry
		CRC32      []byte
		Void       chan []byte
	}
	var all struct{ Tracks tracks }
	if err := Unmarshal(bytes.NewReader(data), &all); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(all.Tracks.TrackEntry, []entry{{1}, {2}, {3}}) {
		t.Fatalf("unexpected default entries: %v", all.Tracks.TrackEntry)
	}

	var last struct {
		Tracks tracks `ebml:",overwrite"`
	}
	ch := make(chan []byte)
	last.Tracks.Void = ch
	last.Tracks.CRC32 = []byte{42}
	if err := Unmarshal(bytes.NewReader(data), &last); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(last.Tracks.TrackEntry, []entry{{2}, {3}}) {
		t.Fatalf("unexpected last entries: %v", last.Tracks.TrackEntry)
	}
	if last.Tracks.Void != ch || !bytes.Equal(last.Tracks.CRC32, []byte{42}) {
		t.Fatal("changed channel or binary field")
	}

	// An empty final Tracks must clear the list even if there is no child to decode.
	empty := []byte{0x16, 0x54, 0xae, 0x6b, 0x80}
	if err := Unmarshal(bytes.NewReader(empty), &last); err != nil {
		t.Fatal(err)
	}
	if len(last.Tracks.TrackEntry) != 0 {
		t.Fatalf("entries after empty Tracks: %v", last.Tracks.TrackEntry)
	}
}

func TestUnmarshal_Tag(t *testing.T) {
	var tagged struct {
		DocCustomNamedType string `ebml:"EBMLDocType"`
	}
	var untagged struct {
		EBMLDocType string
	}

	b := []byte{0x42, 0x82, 0x85, 0x68, 0x6F, 0x67, 0x65, 0x00}

	runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
		if err := Unmarshal(r(), &tagged); err != nil {
			t.Fatalf("Unexpected error: '%v'", err)
		}
		if err := Unmarshal(r(), &untagged); err != nil {
			t.Fatalf("Unexpected error: '%v'", err)
		}

		if tagged.DocCustomNamedType != untagged.EBMLDocType {
			t.Errorf("Unmarshal result to tagged and and untagged struct must be same, tagged: %v, untagged: %v", tagged, untagged)
		}
	})
}

func TestUnmarshal_Map(t *testing.T) {
	b := []byte{
		0x1A, 0x45, 0xDF, 0xA3, 0x8C,
		0x42, 0x82, 0x85, 0x68, 0x6F, 0x67, 0x65, 0x00,
		0xEC, 0x82, 0x00, 0x00,
		0x18, 0x53, 0x80, 0x67, 0xFF,
		0x1F, 0x43, 0xB6, 0x75, 0x80,
		0x1F, 0x43, 0xB6, 0x75, 0x80,
		0x1F, 0x43, 0xB6, 0x75, 0x80,
	}
	expected := map[string]interface{}{
		"EBML": map[string]interface{}{
			"EBMLDocType": "hoge",
			"Void":        []uint8{0, 0},
		},
		"Segment": map[string]interface{}{
			"Cluster": []interface{}{
				map[string]interface{}{},
				map[string]interface{}{},
				map[string]interface{}{},
			},
		},
	}

	t.Run("AllocatedMap", func(t *testing.T) {
		runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
			ret := make(map[string]interface{})
			if err := Unmarshal(r(), &ret); err != nil {
				t.Fatalf("Unexpected error: '%v'", err)
			}

			if !reflect.DeepEqual(expected, ret) {
				t.Errorf("Unmarshal to map differs from expected:\n%#+v\ngot:\n%#+v", expected, ret)
			}
		})
	})

	t.Run("NilMap", func(t *testing.T) {
		runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
			var ret map[string]interface{}
			if err := Unmarshal(r(), &ret); err != nil {
				t.Fatalf("Unexpected error: '%v'", err)
			}

			if !reflect.DeepEqual(expected, ret) {
				t.Errorf("Unmarshal to map differs from expected:\n%#+v\ngot:\n%#+v", expected, ret)
			}
		})
	})
}

func TestUnmarshal_IgnoreUnknown(t *testing.T) {
	b := []byte{
		0x1A, 0x45, 0xDF, 0xA3, 0x8A,
		0x42, 0x82, 0x85, 0x68, 0x6F, 0x67, 0x65, 0x00,
		0x81, 0x81, // 0x81 is not defined in Matroska v4
		0x18, 0x53, 0x80, 0x67, 0xFF,
		0x1F, 0x43, 0xB6, 0x75, 0x80,
		0x1F, 0x43, 0xB6, 0x75, 0x80,
	}
	expected := map[string]interface{}{
		"EBML": map[string]interface{}{
			"EBMLDocType": "hoge",
		},
		"Segment": map[string]interface{}{
			"Cluster": []interface{}{
				map[string]interface{}{},
				map[string]interface{}{},
			},
		},
	}

	runForEachReader(t, b, func(t *testing.T, r func() io.Reader) {
		ret := make(map[string]interface{})
		if err := Unmarshal(r(), &ret, WithIgnoreUnknown(true)); err != nil {
			t.Fatalf("Unexpected error: '%v'", err)
		}

		if !reflect.DeepEqual(expected, ret) {
			t.Errorf("Unmarshal with IgnoreUnknown differs from expected:\n%#+v\ngot:\n%#+v", expected, ret)
		}
	})
}

func TestUnmarshal_Error(t *testing.T) {
	type TestEBML struct {
		Header struct {
		} `ebml:"EBML"`
	}
	t.Run("NilValue", func(t *testing.T) {
		if err := Unmarshal(bytes.NewBuffer([]byte{}), nil); !errors.Is(err, ErrIndefiniteType) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrIndefiniteType, err)
		}
	})
	t.Run("NonPtr", func(t *testing.T) {
		if err := Unmarshal(bytes.NewBuffer([]byte{}), struct{}{}); !errors.Is(err, ErrIncompatibleType) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrIncompatibleType, err)
		}
	})
	t.Run("UnknownElementName", func(t *testing.T) {
		input := &struct {
			Header struct {
			} `ebml:"Unknown"`
		}{}
		if err := Unmarshal(bytes.NewBuffer([]byte{}), input); !errors.Is(err, ErrUnknownElementName) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrUnknownElementName, err)
		}
	})
	t.Run("InvalidTag", func(t *testing.T) {
		input := &struct {
			Header struct {
			} `ebml:"EBML,ivalid"`
		}{}
		if err := Unmarshal(bytes.NewBuffer([]byte{}), input); !errors.Is(err, ErrInvalidTag) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrInvalidTag, err)
		}
	})
	t.Run("UnknownElement", func(t *testing.T) {
		input := &TestEBML{}
		b := []byte{0x81}
		if err := Unmarshal(bytes.NewBuffer(b), input); !errors.Is(err, ErrUnknownElement) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrUnknownElement, err)
		}
	})
	t.Run("NonStaticUnknownElementWithIgnoreUnknown", func(t *testing.T) {
		input := &TestEBML{}
		b := []byte{0x81, 0xFF}
		if err := Unmarshal(
			bytes.NewBuffer(b), input, WithIgnoreUnknown(true),
		); err != nil {
			t.Errorf("Unexpected error: '%v'", err)
		}
	})
	t.Run("ShortUnknownElementWithIgnoreUnknown", func(t *testing.T) {
		input := &TestEBML{}
		b := []byte{0x81, 0x85, 0x00}
		if err := Unmarshal(
			bytes.NewBuffer(b), input, WithIgnoreUnknown(true),
		); err != nil {
			t.Errorf("Unexpected error: '%v'", err)
		}
	})
	t.Run("Short", func(t *testing.T) {
		TestBinaries := map[string][]byte{
			"ElementID": {0x1a, 0x45, 0xdf},
			"DataSize":  {0x42, 0x86, 0x40},
			"UInt(0)":   {0x42, 0x86, 0x84},
			"UInt":      {0x42, 0x86, 0x84, 0x00},
			"Float(0)":  {0x44, 0x89, 0x84},
			"Float":     {0x44, 0x89, 0x84, 0x00},
			"String(0)": {0x42, 0x82, 0x84},
			"String":    {0x42, 0x82, 0x84, 0x00},
		}
		for name, b := range TestBinaries {
			t.Run(name, func(t *testing.T) {
				var val TestEBML
				if err := Unmarshal(bytes.NewBuffer(b), &val); !errors.Is(err, io.ErrUnexpectedEOF) {
					t.Errorf("Expected error: '%v', got: '%v'", io.ErrUnexpectedEOF, err)
				}
			})
		}
	})
	t.Run("ErrorPropagation", func(t *testing.T) {
		TestBinaries := map[string][]byte{
			"UInt":       {0x42, 0x86, 0x84, 0x00, 0x00, 0x00, 0x00},
			"Float":      {0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
			"String":     {0x42, 0x82, 0x84, 0x00, 0x00, 0x00, 0x00},
			"Block":      {0xA3, 0x85, 0x81, 0x00, 0x00, 0x00, 0x00},
			"BlockXiph":  {0xA3, 0x88, 0x81, 0x00, 0x00, 0x02, 0x01, 0x01, 0x00, 0x00},
			"BlockFixed": {0xA3, 0x87, 0x81, 0x00, 0x00, 0x04, 0x01, 0x00, 0x00},
			"BlockEBML":  {0xA3, 0x88, 0x98, 0x00, 0x00, 0x06, 0x01, 0x81, 0x00, 0x00},
		}
		for name, b := range TestBinaries {
			t.Run(name, func(t *testing.T) {
				for i := 1; i < len(b)-1; i++ {
					var val TestEBML
					r := &delayedBrokenReader{b: b, limit: i}
					if err := Unmarshal(r, &val); !errors.Is(err, io.ErrClosedPipe) {
						t.Errorf("Error is not propagated from Reader, limit: %d, expected: '%v', got: '%v'", i, io.ErrClosedPipe, err)
					}
				}
			})
		}
	})
	t.Run("Incompatible", func(t *testing.T) {
		cases := map[string]struct {
			b   []byte
			ret interface{}
			err error
		}{
			"UInt64ToInt64": {
				b: []byte{0x42, 0x87, 0x81, 0x02},
				ret: &struct {
					DocTypeVersion int64 `ebml:"EBMLDocTypeVersion"`
				}{},
				err: ErrIncompatibleType,
			},
			"Int64ToUInt64": {
				b: []byte{0xFB, 0x81, 0xFF},
				ret: &struct {
					ReferenceBlock uint64 `ebml:"ReferenceBlock"`
				}{},
				err: ErrIncompatibleType,
			},
			"Float64ToInt64": {
				b: []byte{0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
				ret: &struct {
					Duration int64 `ebml:"Duration"`
				}{},
				err: ErrIncompatibleType,
			},
			"StringToInt64": {
				b: []byte{0x42, 0x82, 0x85, 0x77, 0x65, 0x62, 0x6d, 0x00},
				ret: &struct {
					EBMLDocType int64 `ebml:"EBMLDocType"`
				}{},
				err: ErrIncompatibleType,
			},
			"UInt64ToInt64Slice": {
				b: []byte{0x42, 0x87, 0x81, 0x02},
				ret: &struct {
					DocTypeVersion []int64 `ebml:"EBMLDocTypeVersion"`
				}{},
				err: ErrIncompatibleType,
			},
			"Int64ToUInt64Slice": {
				b: []byte{0xFB, 0x81, 0xFF},
				ret: &struct {
					ReferenceBlock []uint64 `ebml:"ReferenceBlock"`
				}{},
				err: ErrIncompatibleType,
			},
			"Float64ToInt64Slice": {
				b: []byte{0x44, 0x89, 0x84, 0x00, 0x00, 0x00, 0x00},
				ret: &struct {
					Duration []int64 `ebml:"Duration"`
				}{},
				err: ErrIncompatibleType,
			},
			"StringToInt64Slice": {
				b: []byte{0x42, 0x82, 0x85, 0x77, 0x65, 0x62, 0x6d, 0x00},
				ret: &struct {
					EBMLDocType []int64 `ebml:"EBMLDocType"`
				}{},
				err: ErrIncompatibleType,
			},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				if err := Unmarshal(bytes.NewBuffer(c.b), c.ret); !errors.Is(err, c.err) {
					t.Errorf("Expected error: '%v', got: '%v'", c.err, err)
				}
			})
		}
	})
	t.Run("InvalidSizeElement", func(t *testing.T) {
		TestBinaries := map[string][]byte{
			"UnknownSizeUInt":   {0x42, 0x86, 0xFF, 0x00},
			"UnknownSizeFloat":  {0x44, 0x89, 0xFF, 0x00},
			"UnknownSizeString": {0x44, 0x87, 0xFF, 0x00},
			"UnknownSizeBinary": {0x44, 0x85, 0xFF, 0x00},
			"9BytesUInt":        {0x42, 0x86, 0x89, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
		}
		for name, b := range TestBinaries {
			t.Run(name, func(t *testing.T) {
				var val TestEBML
				if err := Unmarshal(bytes.NewBuffer(b), &val); !errors.Is(err, ErrInvalidElementSize) {
					t.Errorf("Expected error: '%v', got: '%v'", ErrInvalidElementSize, err)
				}
			})
		}
		t.Run("2BytesFloat", func(t *testing.T) {
			var val TestEBML
			b := []byte{0x44, 0x89, 0x82, 0x00, 0x00}
			if err := Unmarshal(bytes.NewBuffer(b), &val); !errors.Is(err, ErrInvalidFloatSize) {
				t.Errorf("Expected error: '%v', got: '%v'", ErrInvalidElementSize, err)
			}
		})
	})
	t.Run("TooLargeElement", func(t *testing.T) {
		TestBinaries := map[string][]byte{
			"Bytes":       {0x44, 0x85, 0x89, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
			"String":      {0x86, 0x89, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
			"SimpleBlock": {0xA3, 0x89, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
		}
		for name, b := range TestBinaries {
			t.Run(name, func(t *testing.T) {
				var val struct {
					TagBinary   []byte `ebml:"TagBinary"`
					CodecID     string `ebml:"CodecID"`
					SimpleBlock Block  `ebml:"SimpleBlock"`
				}
				if err := Unmarshal(
					bytes.NewBuffer(b), &val,
					WithMaxLeafElementSize(8),
				); !errors.Is(err, ErrTooLargeElement) {
					t.Errorf("Expected error: '%v', got: '%v'", ErrInvalidElementSize, err)
				}
			})
		}
	})
	t.Run("FixedLaceInvalidSize", func(t *testing.T) {
		var val struct {
			SimpleBlock Block `ebml:"SimpleBlock"`
		}
		// SimpleBlock with fixed lacing whose declared body size leaves a
		// negative per-frame size. This must return an error, not panic in
		// make([]byte, size) inside the unlacer.
		b := []byte{0xa3, 0x86, 0x30, 0x30, 0x30, 0x30, 0x30, 0x24, 0x00}
		if err := Unmarshal(bytes.NewBuffer(b), &val); !errors.Is(err, ErrFixedLaceUndivisible) {
			t.Errorf("Expected error: '%v', got: '%v'", ErrFixedLaceUndivisible, err)
		}
	})
}

func ExampleUnmarshal_partial() {
	TestBinary := []byte{
		0x1a, 0x45, 0xdf, 0xa3, 0x84, // EBML
		0x42, 0x87, 0x81, 0x02, // DocTypeVersion = 2
		0x18, 0x53, 0x80, 0x67, 0xFF, // Segment
		0x16, 0x54, 0xae, 0x6b, 0x85, // Tracks
		0xae, 0x83, // TrackEntry[0]
		0xd7, 0x81, 0x01, // TrackNumber=1
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster
		0xE7, 0x81, 0x00, // Timecode
		0xA3, 0x86, 0x81, 0x00, 0x00, 0x88, 0xAA, 0xCC, // SimpleBlock
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster
		0xE7, 0x81, 0x0a, // Timecode
		0xA3, 0x86, 0x81, 0x00, 0x00, 0x88, 0xBB, 0xDD, // SimpleBlock
	}

	type TestHeader struct {
		Header  map[string]interface{} `ebml:"EBML"`
		Segment struct {
			Tracks map[string]interface{} `ebml:"Tracks,stop"` // Stop unmarshalling after reading this element
		}
	}
	type TestClusters struct {
		Cluster []struct {
			Timecode    uint64
			SimpleBlock []Block
		}
	}

	r := bytes.NewReader(TestBinary)

	var header TestHeader
	if err := Unmarshal(r, &header); !errors.Is(err, ErrReadStopped) {
		panic("Unmarshal failed")
	}
	fmt.Printf("First unmarshal: %v\n", header)

	var clusters TestClusters
	if err := Unmarshal(r, &clusters); err != nil {
		panic("Unmarshal failed")
	}
	fmt.Printf("Second unmarshal: %v\n", clusters)

	// Output:
	// First unmarshal: {map[EBMLDocTypeVersion:2] {map[TrackEntry:map[TrackNumber:1]]}}
	// Second unmarshal: {[{0 [{1 0 true true 0 false [[170 204]]}]} {10 [{1 0 true true 0 false [[187 221]]}]}]}
}

func BenchmarkUnmarshal(b *testing.B) {
	TestBinary := []byte{
		0x1a, 0x45, 0xdf, 0xa3, // EBML
		0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x10, // 0x10
		0x42, 0x82, 0x85, 0x77, 0x65, 0x62, 0x6d, 0x00, // DocType = webm
		0x42, 0x87, 0x81, 0x02, // DocTypeVersion = 2
		0x42, 0x85, 0x81, 0x02, // DocTypeReadVersion = 2
		0x18, 0x53, 0x80, 0x67, 0xFF, // Segment
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster
		0xE7, 0x81, 0x00, // Timecode
		0xA3, 0x86, 0x81, 0x00, 0x00, 0x88, 0xAA, 0xCC, // SimpleBlock
		0xA3, 0x86, 0x81, 0x00, 0x10, 0x88, 0xAA, 0xCC, // SimpleBlock
		0xA3, 0x86, 0x81, 0x00, 0x20, 0x88, 0xAA, 0xCC, // SimpleBlock
		0x1F, 0x43, 0xB6, 0x75, 0xFF, // Cluster
		0xE7, 0x81, 0x10, // Timecode
		0xA3, 0x86, 0x81, 0x00, 0x00, 0x88, 0xAA, 0xCC, // SimpleBlock
		0xA3, 0x86, 0x81, 0x00, 0x10, 0x88, 0xAA, 0xCC, // SimpleBlock
		0xA3, 0x86, 0x81, 0x00, 0x20, 0x88, 0xAA, 0xCC, // SimpleBlock
	}
	type TestEBML struct {
		Header struct {
			DocType            string `ebml:"EBMLDocType"`
			DocTypeVersion     uint64 `ebml:"EBMLDocTypeVersion"`
			DocTypeReadVersion uint64 `ebml:"EBMLDocTypeReadVersion"`
		} `ebml:"EBML"`
		Segment []struct {
			Cluster struct {
				Timecode    uint64
				SimpleBlock []Block
			}
		}
	}

	var ret TestEBML

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := Unmarshal(bytes.NewReader(TestBinary), &ret); err != nil {
			b.Fatalf("Unexpected error: '%v'", err)
		}
	}
}

func TestUnmarshal_DeeplyNestedMaster(t *testing.T) {
	// A stream consisting only of nested master elements (ChapterAtom, 0xB6,
	// with unknown data size 0xFF) must not recurse without bound. Without a
	// depth limit this exhausts the goroutine stack and crashes the process
	// with a fatal "stack overflow" for a small (a few MB) untrusted input.
	var buf bytes.Buffer
	for i := 0; i < maxElementDepth*4; i++ {
		buf.Write([]byte{0xB6, 0xFF})
	}

	var out struct{}
	err := Unmarshal(bytes.NewReader(buf.Bytes()), &out)
	if !errors.Is(err, ErrElementTooDeep) {
		t.Fatalf("expected ErrElementTooDeep, got %v", err)
	}
}

func TestUnmarshal_PositionsAfterUnknownSize(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		segmentSize, clusterSize bool
	}{
		{"unknown segments and clusters", false, false},
		{"known clusters", false, true},
		{"known segments and clusters", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte{
				0x1A, 0x45, 0xDF, 0xA3, 0x84, 0x42, 0x87, 0x81, 0x02,
				0x18, 0x53, 0x80, 0x67, 0xFF,
				0x1F, 0x43, 0xB6, 0x75, 0xFF, 0xE7, 0x81, 0x01,
				0x1F, 0x43, 0xB6, 0x75, 0xFF, 0xE7, 0x81, 0x02,
				0x1A, 0x45, 0xDF, 0xA3, 0x84, 0x42, 0x87, 0x81, 0x02,
				0x18, 0x53, 0x80, 0x67, 0xFF,
				0x1F, 0x43, 0xB6, 0x75, 0xFF, 0xE7, 0x81, 0x03,
			}
			if tc.segmentSize {
				data[13] = 0x90
				data[43] = 0x88
			}
			if tc.clusterSize {
				data[18] = 0x83
				data[26] = 0x83
				data[48] = 0x83
			}
			runForEachReader(t, data, func(t *testing.T, reader func() io.Reader) {
				var got struct {
					EBML struct {
						DocTypeVersion uint64 `ebml:"EBMLDocTypeVersion"`
					}
					Segment struct{ Cluster []struct{ Timecode uint64 } }
				}
				elements := make(map[string][]*Element)
				if err := Unmarshal(reader(), &got, WithElementReadHooks(withElementMap(elements))); err != nil {
					t.Fatal(err)
				}
				want := map[string][]uint64{
					"EBML": {0, 30}, "EBML.EBMLDocTypeVersion": {5, 35},
					"Segment": {9, 39}, "Segment.Cluster": {14, 22, 44},
					"Segment.Cluster.Timestamp": {19, 27, 49},
				}
				if positions := elementPositionMap(elements); !reflect.DeepEqual(positions, want) {
					t.Errorf("positions = %v, want %v", positions, want)
				}
				if len(got.Segment.Cluster) != 3 {
					t.Fatalf("decoded %d clusters, want 3", len(got.Segment.Cluster))
				}
				if !tc.clusterSize {
					for _, elem := range elements["Segment.Cluster"] {
						if elem.Size != SizeUnknown {
							t.Errorf("unknown size became %d", elem.Size)
						}
					}
				}
			})
		})
	}
}
