package importpinidentity

import "testing"

func TestCanonical_UTF16KeyOrder_DiffersFromRuneOrder(t *testing.T) {
	node := object{
		"\ue000":     {text: "bmp"},
		"\U0001f600": {text: "astral"},
	}
	want := "{\"\U0001f600\":\"astral\",\"\ue000\":\"bmp\"}"
	if actual := string(appendObject(nil, node)); actual != want {
		t.Fatalf("UTF-16 key order differs: %q", actual)
	}
}

func TestCanonical_StringEscapes_PreserveUTF8AndMinimalEscaping(t *testing.T) {
	input := string([]rune{'"', '\\', '/', '\b', '\f', '\n', '\r', '\t', 0, 0x1f, '<', '>', '&', 0x2028, 0x2029, 0xfffd})
	want := `"\"\\/\b\f\n\r\t\u0000\u001f<>&` + "\u2028\u2029\ufffd" + `"`
	if actual := string(appendString(nil, input)); actual != want {
		t.Fatalf("canonical string bytes differ: %q", actual)
	}
}
