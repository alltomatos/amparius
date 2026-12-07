package identity

import (
	"errors"
	"unicode"
)

// ErrPasswordPolicy é D-PWD1 (decisão do Ronaldo, 07/12/2026): toda senha
// definida pelo próprio usuário (bootstrap/recovery) ou por um administrador
// (reset) precisa ter ao menos 6 caracteres, com pelo menos uma letra e um
// número. Senha vazia também cai aqui — não mais em VALIDATION_ERROR/"corpo
// inválido", porque o problema é a política de senha, não o formato do
// corpo.
var ErrPasswordPolicy = errors.New("senha não atende à política mínima")

const minPasswordLen = 6

// validatePassword aplica D-PWD1. Contagem em runas (não bytes) para não
// penalizar senha com acentuação.
func validatePassword(password string) error {
	if len([]rune(password)) < minPasswordLen {
		return ErrPasswordPolicy
	}
	var hasLetter, hasDigit bool
	for _, r := range password {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		return ErrPasswordPolicy
	}
	return nil
}
