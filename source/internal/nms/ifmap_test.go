package nms

import (
	"encoding/json"
	"reflect"
	"testing"
)

// The plain reader gives what encoding/json gives, on whatever it is handed.
func TestIfCountersSameAsJSON(t *testing.T) {
	for _, in := range []string{
		`{}`, ` { } `, `null`, `{"a":[1,2,3,4,5,6,7,8,9,10]}`, `{"1/1/1":[0,-5,3,4,5,6,7,8,9,9223372036854775807],"1/1/2":[1,1,1,1,1,1,1,1,1,1]}`,
		`{"a":[1,2,3]}`, `{"a":[1,2,3,4,5,6,7,8,9,10,11]}`, `{"a\"b":[1,2,3,4,5,6,7,8,9,10]}`, `{"a":[1.5,2,3,4,5,6,7,8,9,10]}`,
		`{ "a" : [ 1 , 2 , 3 , 4 , 5 , 6 , 7 , 8 , 9 , 10 ] , "b" : [1,2,3,4,5,6,7,8,9,10] }`, `{"a":[1,2,3,4,5,6,7,8,9,10],}`,
		`{"a":[1,2,3,4,5,6,7,8,9,10]`, `{"a":[1,2,3,4,5,6,7,8,9,]}`, `{"a":[-,2,3,4,5,6,7,8,9,10]}`, `[1]`, `{"a":null}`, `{"a":[99999999999999999999,2,3,4,5,6,7,8,9,10]}`,
		`{"é":[1,2,3,4,5,6,7,8,9,10]}`, `{"a":[1,2,3,4,5,6,7,8,9,10],"a":[0,0,0,0,0,0,0,0,0,1]}`,
	} {
		var want map[string][10]int64
		werr := json.Unmarshal([]byte(in), &want)
		var got IfCounters
		gerr := json.Unmarshal([]byte(in), &got)
		if (werr == nil) != (gerr == nil) {
			t.Errorf("%s: error %v, want %v", in, gerr, werr)
			continue
		}
		if werr == nil && !reflect.DeepEqual(map[string][10]int64(got), want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("%s: %v, want %v", in, got, want)
		}
	}
}

// A line read by splitIf is the sample encoding/json reads, and a line that is cut short or odd is not taken by it.
func TestSplitIf(t *testing.T) {
	s := perfSample(1700000000, 5)
	s.CPU = new(float64)
	s.Probe = map[string]ProbeSample{"ping": {State: "up"}}
	b, _ := json.Marshal(s)
	var want Sample
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	rest, m, ok := splitIf(b, nil)
	if !ok {
		t.Fatal("not split")
	}
	var got Sample
	if err := json.Unmarshal(rest, &got); err != nil {
		t.Fatal(string(rest), err)
	}
	got.If = m
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	for _, bad := range []string{string(b[:len(b)/2]), `{"t":1,"n":"a\"b","if":{}}`, `{"t":1,"cpu":3}`, `{"x":1}`, `{"t":1,"if":{"a":[1]}}`} {
		if _, _, ok := splitIf([]byte(bad), nil); ok {
			t.Errorf("%s taken", bad)
		}
	}
	if r, m, ok := splitIf([]byte(`{"t":5,"if":{}}`), nil); !ok || string(r) != `{"t":5}` || m == nil {
		t.Errorf("empty: %s %v %v", r, m, ok)
	}
}
