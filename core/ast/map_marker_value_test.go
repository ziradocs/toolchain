// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

package ast

import (
	"encoding/json"
	"reflect"
	"testing"
)

// omitempty se llevaba el 0: un marcador que vale 0 se leía como uno sin valor.
func TestMapMarker_JSONKeepsAZeroValue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		marker MapMarker
		want   string
		has    bool
	}{
		{"written zero", MapMarker{Lat: 1, Lng: 2, Label: "A", ValueSet: true, Color: "red"}, `{"lat":1,"lng":2,"label":"A","value":0,"color":"red"}`, true},
		{"no value", MapMarker{Lat: 1, Lng: 2, Label: "A"}, `{"lat":1,"lng":2,"label":"A"}`, false},
		{"built by hand", MapMarker{Lat: 1, Lng: 2, Label: "A", Value: 4.5, Size: "large", Details: "d"}, `{"lat":1,"lng":2,"label":"A","value":4.5,"size":"large","details":"d"}`, true},
		{"negative", MapMarker{Value: -3}, `{"lat":0,"lng":0,"label":"","value":-3}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Dentro de una lista y por valor, como van en MapElement.
			got, err := json.Marshal(MapElement{Markers: []MapMarker{tc.marker}}.Markers)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "["+tc.want+"]" {
				t.Errorf("got %s, want [%s]", got, tc.want)
			}
			var back []MapMarker
			if err := json.Unmarshal(got, &back); err != nil {
				t.Fatal(err)
			}
			if back[0].HasValue() != tc.has || back[0].Value != tc.marker.Value {
				t.Errorf("read back %+v, want a value: %v", back[0], tc.has)
			}
			again, _ := json.Marshal(back)
			if string(again) != string(got) {
				t.Errorf("round trip changed it: %s", again)
			}
		})
	}
}

// mapMarkerJSON repite los campos de MapMarker: uno nuevo que se agregue sólo
// en MapMarker se perdería del JSON sin que el esquema lo delate.
func TestMapMarker_JSONHasEveryField(t *testing.T) {
	tags := func(v any) (all []string) {
		for typ, i := reflect.TypeOf(v), 0; i < typ.NumField(); i++ {
			if tag := typ.Field(i).Tag.Get("json"); tag != "-" {
				all = append(all, typ.Field(i).Name+" "+tag)
			}
		}
		return all
	}
	if marker, written := tags(MapMarker{}), tags(mapMarkerJSON{}); !reflect.DeepEqual(marker, written) {
		t.Errorf("MapMarker has %v, and its JSON has %v", marker, written)
	}
	full := MapMarker{Lat: 1, Lng: 2, Label: "a", Value: 3, Color: "b", Size: "c", Details: "d", ValueSet: true}
	data, err := json.Marshal(full)
	if err != nil {
		t.Fatal(err)
	}
	var back MapMarker
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if back != full {
		t.Errorf("read back %+v, want %+v", back, full)
	}
	for i, v := 0, reflect.ValueOf(full); i < v.NumField(); i++ {
		if v.Field(i).IsZero() {
			t.Errorf("%s has no value in this test", v.Type().Field(i).Name)
		}
	}
}
