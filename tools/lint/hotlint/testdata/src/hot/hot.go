// Package hot is marked hot: every rule applies.
//
//god3:hot
package hot

import (
	"fmt" // want `hotlint: hot package imports fmt`
	"maps"
	"reflect" // want `hotlint: hot package imports reflect`
)

type shape interface{ area() float32 }

type square struct{ side float32 }

func (s square) area() float32 { return s.side * s.side }

type holder struct{ s shape }

var _ = fmt.Sprint
var _ = reflect.TypeOf

func loops(n int) {
	for i := 0; i < n; i++ {
		defer func() {}() // want `hotlint: defer inside a loop`
	}
	for range n {
		func() {
			defer func() {}() // a defer in a function literal is not in the loop
		}()
	}
	defer func() {}() // outside any loop: fine
}

func mapAccess(m map[int]int, k int) int {
	v := m[k]     // want `hotlint: map access`
	m[k] = v + 1  // want `hotlint: map access`
	delete(m, k)  // want `hotlint: map delete`
	clear(m)      // want `hotlint: map clear`
	for range m { // want `hotlint: range over a map`
	}
	_ = maps.Clone(m) // want `hotlint: maps.Clone`
	return len(m)
}

func conversions(sq square, s shape, xs []shape, ch chan shape) (shape, any) {
	var a shape = sq    // want `hotlint: conversion of square to interface shape`
	s = sq              // want `hotlint: conversion of square to interface shape`
	take(sq)            // want `hotlint: conversion of square to interface shape`
	variadic(1, 2)      // want `hotlint: conversion of int to interface any` `hotlint: conversion of int to interface any`
	xs = append(xs, sq) // want `hotlint: conversion of square to interface shape`
	_ = holder{s: sq}   // want `hotlint: conversion of square to interface shape`
	_ = []shape{sq}     // want `hotlint: conversion of square to interface shape`
	ch <- sq            // want `hotlint: conversion of square to interface shape`
	_ = any(3)          // want `hotlint: conversion of int to interface any`
	_ = s == shape(nil) // interface to interface: fine
	_ = s == sq         // want `hotlint: conversion of square to interface shape`
	_ = s.(square)      // want `hotlint: type assertion`
	switch s.(type) {   // want `hotlint: type switch`
	}
	_ = s.area()         // calling through an interface is not a conversion
	var none shape = nil // nil is not a conversion
	_, _ = a, none
	if s == nil {
		panic("hot: nil shape") // a panic value is exempt
	}
	return sq, 1 // want `hotlint: conversion of square to interface shape` `hotlint: conversion of int to interface any`
}

func take(shape)           {}
func variadic(...any)      {}
func generic[T any](v T) T { return v }

func ok(xs []float32, sq square) float32 {
	var sum float32
	for _, x := range xs {
		sum += x
	}
	return generic(sum) + sq.area()
}
