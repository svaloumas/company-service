// Package auth holds the users, their passwords and their access tokens.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"unicode/utf8"
	"uuid"

	"golang.org/x/crypto/bcrypt"
)

const (
	bcryptCost        = 12
	minPasswordLength = 12 // characters
	maxPasswordBytes  = 72 // the limit of bcrypt
)

var (
	// ErrInvalidCredentials means that the email or the password is wrong. It
	// does not say which one, so that nobody can find out who has an account.
	ErrInvalidCredentials = errors.New("wrong email or password")
	// ErrEmailTaken means that another user has the same email.
	ErrEmailTaken = errors.New("email is already in use")
	// ErrUserNotFound means that no user has the given email.
	ErrUserNotFound = errors.New("user not found")
)

// User can log in and change companies.
type User struct {
	ID           uuid.UUID
	Email        string
	PasswordHash string
}

// Repository stores the users.
type Repository interface {
	// Create returns ErrEmailTaken if the email is in use.
	Create(ctx context.Context, u User) error

	// GetByEmail ignores the case of email. It returns ErrUserNotFound if there
	// is no such user.
	GetByEmail(ctx context.Context, email string) (User, error)
}

// Service creates users and logs them in.
type Service struct {
	repo   Repository
	tokens *Tokens
	cost   int // of bcrypt, lower in the tests because it is slow on purpose

	// fakeHash is checked when the user does not exist, see Login.
	fakeHash []byte
}

// NewService returns a service that stores the users in repo.
func NewService(repo Repository, tokens *Tokens) (*Service, error) {
	return newService(repo, tokens, bcryptCost)
}

func newService(repo Repository, tokens *Tokens, cost int) (*Service, error) {
	fakeHash, err := bcrypt.GenerateFromPassword([]byte("not a real password"), cost)
	if err != nil {
		return nil, fmt.Errorf("create fake hash: %w", err)
	}
	return &Service{repo: repo, tokens: tokens, cost: cost, fakeHash: fakeHash}, nil
}

// CreateUser stores a new user.
func (s *Service) CreateUser(ctx context.Context, email, password string) error {
	if !validEmail(email) {
		return fmt.Errorf("%q is not a valid email", email)
	}
	if utf8.RuneCountInString(password) < minPasswordLength || len(password) > maxPasswordBytes {
		return fmt.Errorf("the password must have at least %d characters and at most %d bytes",
			minPasswordLength, maxPasswordBytes)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	return s.repo.Create(ctx, User{ID: uuid.NewV7(), Email: email, PasswordHash: string(hash)})
}

// Login returns an access token, or ErrInvalidCredentials if the email or the
// password is wrong.
func (s *Service) Login(ctx context.Context, email, password string) (string, error) {
	user, err := s.findUser(ctx, email)
	if errors.Is(err, ErrUserNotFound) {
		// Check a password anyway. A faster answer would reveal that the user
		// does not exist.
		_ = bcrypt.CompareHashAndPassword(s.fakeHash, []byte(password))
		return "", ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", ErrInvalidCredentials
	}
	return s.tokens.Issue(user.ID)
}

func (s *Service) findUser(ctx context.Context, email string) (User, error) {
	if !validEmail(email) {
		return User{}, ErrUserNotFound
	}
	return s.repo.GetByEmail(ctx, email)
}

// validEmail accepts a plain address, without a name such as "Stef <a@b.c>".
func validEmail(email string) bool {
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email
}
