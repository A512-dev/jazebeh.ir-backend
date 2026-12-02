package dto

// CustomerTokenResponse documents the token and customer data returned by authentication endpoints.
type CustomerTokenResponse struct {
	AccessToken  string          `json:"access_token"`
	RefreshToken string          `json:"refresh_token"`
	TokenType    string          `json:"token_type"`
	ExpiresIn    int             `json:"expires_in"`
	Customer     AuthCustomerDTO `json:"customer"`
}

type PasswordResetTokenResponse struct {
	CustomerTokenResponse
	PasswordChangedAt string `json:"password_changed_at"`
}

type AdminTokenResponse struct {
	AccessToken  string   `json:"access_token"`
	RefreshToken string   `json:"refresh_token"`
	TokenType    string   `json:"token_type"`
	ExpiresIn    int      `json:"expires_in"`
	Admin        AdminDTO `json:"admin"`
}
