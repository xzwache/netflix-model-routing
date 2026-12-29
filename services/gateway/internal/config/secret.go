package config

type Secret struct {
	value string
}

func NewSecret(value string) Secret { return Secret{value: value} }

func (secret Secret) Reveal() string               { return secret.value }
func (secret Secret) String() string               { return "[hidden]" }
func (secret Secret) GoString() string             { return "[hidden]" }
func (secret Secret) MarshalText() ([]byte, error) { return []byte("[hidden]"), nil }
