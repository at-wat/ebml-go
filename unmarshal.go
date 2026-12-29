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
	"io"
	"reflect"
)

// ErrUnknownElement means that a decoded element is not known.
var ErrUnknownElement = errors.New("unknown element")

// ErrIndefiniteType means that a marshal/unmarshal destination type is not valid.
var ErrIndefiniteType = errors.New("marshal/unmarshal to indefinite type")

// ErrIncompatibleType means that an element is not convertible to a corresponding struct field.
var ErrIncompatibleType = errors.New("marshal/unmarshal to incompatible type")

// ErrInvalidElementSize means that an element has an inconsistent size. e.g., element size larger than its parent element size, invalid scalar size, or unknown size of a non-master element.
var ErrInvalidElementSize = errors.New("invalid element size")

// ErrReadStopped is returned if unmarshaler finished to read element which has stop tag.
var ErrReadStopped = errors.New("read stopped")

// ErrElementTooDeep means that the master element nesting depth exceeded the
// maximum accepted by Unmarshal. It guards against unbounded recursion (and the
// resulting stack exhaustion) when decoding deeply nested untrusted input.
var ErrElementTooDeep = errors.New("element nesting too deep")

// maxElementDepth is the maximum master element nesting depth accepted by
// Unmarshal. Real-world EBML/Matroska files nest only a handful of levels, so
// this bound is far above any legitimate document while preventing a crafted
// stream of nested master elements from recursing until the goroutine stack
// overflows.
const maxElementDepth = 1024

// DefaultMaxLeafElementSize is the default maximum leaf element size accepted by Unmarshal.
const DefaultMaxLeafElementSize = 128 * 1024 * 1024

// Unmarshal EBML stream.
//
// On a struct field representing a master element, the `ebml:",overwrite"`
// tag clears its direct list fields at the start of each occurrence.
// For example, repeated Tracks elements then retain only the TrackEntry
// list from the last Tracks. By default, entries accumulate across occurrences.
func Unmarshal(r io.Reader, val interface{}, opts ...UnmarshalOption) error {
	options := &UnmarshalOptions{
		maxElementSize: DefaultMaxLeafElementSize,
	}
	for _, o := range opts {
		if err := o(options); err != nil {
			return err
		}
	}

	vo := reflect.ValueOf(val)
	if !vo.IsValid() {
		return wrapErrorf(ErrIndefiniteType, "unmarshalling to %T", val)
	}
	if vo.Kind() != reflect.Ptr {
		return wrapErrorf(ErrIncompatibleType, "unmarshalling to %T", val)
	}

	vd := &valueDecoder{
		maxElementSize: options.maxElementSize,
	}

	voe := vo.Elem()
	// Unify the behavior of the reader to always return `io.EOF` with `n == 0`.
	rr := &rollbackReaderNop{Reader: r}
	for {
		if _, _, err := vd.readElement(rr, SizeUnknown, voe, 0, 0, nil, ElementInvalid, false, options); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (vd *valueDecoder) readElement(r0 io.Reader, n int64, vo reflect.Value, depth int, pos uint64, parent *Element, self ElementType, overwrite bool, options *UnmarshalOptions) (io.Reader, uint64, error) {
	if depth > maxElementDepth {
		return nil, pos, wrapErrorf(ErrElementTooDeep, "unmarshalling nested element at depth %d", depth)
	}
	pos0 := pos
	var r rollbackReader
	if options.ignoreUnknown {
		r = &rollbackReaderImpl{}
	} else {
		r = &rollbackReaderNop{}
	}
	if n != SizeUnknown {
		r.Set(io.LimitReader(r0, n))
	} else {
		r.Set(r0)
	}

	var mapOut bool
	type fieldDef struct {
		v         reflect.Value
		stop      bool
		overwrite bool
	}
	fieldMap := make(map[ElementType]fieldDef)
	switch vo.Kind() {
	case reflect.Struct:
		for i := 0; i < vo.NumField(); i++ {
			f := fieldDef{
				v: vo.Field(i),
			}
			var name string
			if n, ok := vo.Type().Field(i).Tag.Lookup("ebml"); ok {
				t, err := parseTag(n)
				if err != nil {
					return nil, pos, err
				}
				name = t.name
				f.stop = t.stop
				f.overwrite = t.overwrite
			}
			if name == "" {
				name = vo.Type().Field(i).Name
			}
			t, err := ElementTypeFromString(name)
			if err != nil {
				return nil, pos, err
			}
			if overwrite && f.v.Kind() == reflect.Slice && f.v.CanSet() {
				// A binary []byte holds one value, not a list of children.
				if t.DataType() != DataTypeBinary || f.v.Type() != reflect.TypeOf([]byte(nil)) {
					f.v.Set(reflect.Zero(f.v.Type()))
				}
			}
			fieldMap[t] = f
		}
	case reflect.Map:
		mapOut = true
	}

	for {
		r.Reset()

		var headerSize uint64
		e, nb, err := vd.readVUInt(r)
		headerSize += uint64(nb)
		if err != nil {
			if nb == 0 && err == io.ErrUnexpectedEOF {
				return nil, pos, io.EOF
			}
			if options.ignoreUnknown {
				return nil, pos, nil
			}
			return nil, pos, err
		}
		v, ok := revTable[uint32(e)]
		if !ok {
			if options.ignoreUnknown {
				r.RollbackTo(1)
				pos++
				continue
			}
			return nil, pos, wrapErrorf(ErrUnknownElement, "unmarshalling element 0x%x", e)
		}

		size, nb, err := vd.readDataSize(r)
		headerSize += uint64(nb)

		if n != SizeUnknown && pos+headerSize+size > pos0+uint64(n) {
			err = ErrInvalidElementSize
		}
		if err == nil && size == SizeUnknown && v.t != DataTypeMaster {
			err = wrapErrorf(ErrInvalidElementSize, "unknown size %s", v.t)
		}

		if err != nil {
			if options.ignoreUnknown {
				r.RollbackTo(1)
				pos++
				continue
			}
			return nil, pos, err
		}

		var vnext reflect.Value
		var stopHere, overwriteChildren bool
		if vn, ok := fieldMap[v.e]; ok {
			if !mapOut {
				vnext = vn.v
			}
			stopHere = vn.stop
			overwriteChildren = vn.overwrite
		}

		var chanSend reflect.Value
		var elem *Element
		if len(options.hooks) > 0 && vnext.IsValid() {
			elem = &Element{
				Name:     v.e.String(),
				Type:     v.e,
				Position: pos,
				Size:     size,
				Parent:   parent,
			}
		}
		if vnext.Kind() == reflect.Chan {
			chanSend = vnext
			vnext = reflect.New(vnext.Type().Elem()).Elem()
		}

		switch v.t {
		case DataTypeMaster:
			// Detect the end of the unknown-sized element.
			// https://www.rfc-editor.org/rfc/rfc8794.html#section-6.2
			if (v.top && table[self].top) || (v.e == ElementEBML && self != ElementInvalid && n == SizeUnknown) {
				sizeBytes := encodeDataSize(size, uint64(nb))
				if size == SizeUnknown {
					// Keep the original width when replaying an unknown-size header.
					sizeBytes = bytes.Repeat([]byte{0xff}, nb)
					sizeBytes[0] >>= uint(nb - 1)
				}
				b := bytes.Join([][]byte{table[v.e].b, sizeBytes}, []byte{})
				return bytes.NewBuffer(b), pos, io.EOF
			}
			var vn reflect.Value
			if mapOut {
				vnext = reflect.ValueOf(make(map[string]interface{}))
				vn = vnext
			} else {
				if vnext.IsValid() && vnext.CanSet() {
					switch vnext.Kind() {
					case reflect.Ptr:
						vnext.Set(reflect.New(vnext.Type().Elem()))
						vn = vnext.Elem()
					case reflect.Slice:
						vnext.Set(reflect.Append(vnext, reflect.New(vnext.Type().Elem()).Elem()))
						vn = vnext.Index(vnext.Len() - 1)
					default:
						vn = vnext
					}
				}
			}
			if elem != nil {
				elem.Value = vn.Interface()
			}
			r0, endPos, err := vd.readElement(r, int64(size), vn, depth+1, pos+headerSize, elem, v.e, overwriteChildren, options)
			if err != nil && err != io.EOF {
				return r0, pos, err
			}
			if size == SizeUnknown {
				size = endPos - pos - headerSize
			}
			if r0 != nil {
				r.Set(io.MultiReader(r0, r.Get()))
			}
		default:
			val, err := vd.decode(v.t, r, size)
			if err != nil {
				if options.ignoreUnknown {
					r.RollbackTo(1)
					pos++
					continue
				}
				return nil, pos, err
			}
			vr := reflect.ValueOf(val)
			if mapOut {
				vnext = vr
			} else {
				if vnext.IsValid() && vnext.CanSet() {
					switch {
					case vr.Type() == vnext.Type():
						vnext.Set(vr)
					case isConvertible(vr.Type(), vnext.Type()):
						vnext.Set(vr.Convert(vnext.Type()))
					case vnext.Kind() == reflect.Slice:
						t := vnext.Type().Elem()
						switch {
						case vr.Type() == t:
							vnext.Set(reflect.Append(vnext, vr))
						case isConvertible(vr.Type(), t):
							vnext.Set(reflect.Append(vnext, vr.Convert(t)))
						default:
							return nil, pos, wrapErrorf(
								ErrIncompatibleType, "unmarshalling %s to %s", vnext.Type(), vr.Type(),
							)
						}
					default:
						return nil, pos, wrapErrorf(
							ErrIncompatibleType, "unmarshalling %s to %s", vnext.Type(), vr.Type(),
						)
					}
				}
			}
			if elem != nil {
				elem.Value = vr.Interface()
			}
		}
		if mapOut {
			t := vo.Type()
			if vo.IsNil() && t.Kind() == reflect.Map {
				vo.Set(reflect.MakeMap(t))
			}
			key := reflect.ValueOf(v.e.String())
			if e := vo.MapIndex(key); e.IsValid() {
				switch {
				case e.Elem().Kind() == reflect.Slice && v.t != DataTypeBinary:
					vnext = reflect.Append(e.Elem(), vnext)
				default:
					vnext = reflect.ValueOf([]interface{}{
						e.Elem().Interface(),
						vnext.Interface()},
					)
				}
			}
			vo.SetMapIndex(key, vnext)
		}
		if chanSend.IsValid() {
			chanSend.Send(vnext)
		}
		if elem != nil {
			for _, hook := range options.hooks {
				hook(elem)
			}
		}

		pos += headerSize + size
		if stopHere {
			return nil, pos, ErrReadStopped
		}
	}
}

// UnmarshalOption configures a UnmarshalOptions struct.
type UnmarshalOption func(*UnmarshalOptions) error

// UnmarshalOptions stores options for unmarshalling.
type UnmarshalOptions struct {
	hooks          []func(elem *Element)
	ignoreUnknown  bool
	maxElementSize uint64
}

// WithElementReadHooks returns an UnmarshalOption which registers element hooks.
func WithElementReadHooks(hooks ...func(*Element)) UnmarshalOption {
	return func(opts *UnmarshalOptions) error {
		opts.hooks = hooks
		return nil
	}
}

// WithIgnoreUnknown returns an UnmarshalOption which makes Unmarshal ignoring unknown element with static length.
func WithIgnoreUnknown(ignore bool) UnmarshalOption {
	return func(opts *UnmarshalOptions) error {
		opts.ignoreUnknown = ignore
		return nil
	}
}

// WithMaxLeafElementSize returns an UnmarshalOption which limits maximum leaf element size during unmarshal.
// This option is applied to dynamic-size leaf elements like Binary, String, and Block.
// Defaults to DefaultMaxLeafElementSize and can be turned off by setting 0.
// Recommended to set this option with a proper size when processing untrusted input.
func WithMaxLeafElementSize(n uint64) UnmarshalOption {
	return func(opts *UnmarshalOptions) error {
		opts.maxElementSize = uint64(n)
		return nil
	}
}
