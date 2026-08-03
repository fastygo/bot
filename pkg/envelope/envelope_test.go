package envelope

import "testing"

func TestSignVerify(t *testing.T) {
	key := []byte("test-key")
	e := Envelope{
		ID:         "1",
		Kind:       KindLogic,
		Seq:        1,
		Nonce:      "n1",
		Ciphertext: EncodePlainForTest([]byte(`{"prompts":[]}`)),
		WriterRole: "admin",
	}
	if err := SignHMAC(&e, key); err != nil {
		t.Fatal(err)
	}
	if err := VerifyHMAC(e, key); err != nil {
		t.Fatal(err)
	}
	e.Ciphertext = EncodePlainForTest([]byte("tampered"))
	if err := VerifyHMAC(e, key); err == nil {
		t.Fatal("expected invalid signature")
	}
}
