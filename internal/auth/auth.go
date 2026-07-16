// Package auth fournit l'authentification de s3ctl. Le MVP implémente une
// authentification locale (admin unique) et une session par cookie signé.
// L'interface Authenticator permet de brancher un fournisseur OIDC (Keycloak)
// ultérieurement sans toucher au reste du code.
package auth

// Authenticator vérifie des identifiants et renvoie l'identité (« actor ») en
// cas de succès.
type Authenticator interface {
	Authenticate(username, password string) (actor string, ok bool)
}
