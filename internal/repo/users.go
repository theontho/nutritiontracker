package repo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/theontho/nutritiontracker/internal/auth"
	"github.com/theontho/nutritiontracker/internal/model"
)

// UserRepository manages users and bearer token hashes.
type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(conn *sql.DB) *UserRepository {
	return &UserRepository{db: conn}
}

func generateBearerToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate bearer token: %w", err)
	}
	// Matches Python's secrets.token_urlsafe(32): 32 random bytes, URL-safe base64 without padding.
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// ListAll returns all users ordered by ID.
func (r *UserRepository) ListAll(ctx context.Context) ([]model.User, error) {
	rows, err := r.db.QueryContext(
		ctx,
		"SELECT id, name, created_at, updated_at FROM users ORDER BY id",
	)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.User, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		out = append(out, *u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate users: %w", err)
	}
	return out, nil
}

// GetByID retrieves a user by ID.
func (r *UserRepository) GetByID(ctx context.Context, userID int64) (*model.User, error) {
	u, err := scanUser(r.db.QueryRowContext(
		ctx,
		"SELECT id, name, created_at, updated_at FROM users WHERE id = ?",
		userID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, NotFound("User not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get user %d: %w", userID, err)
	}
	return u, nil
}

// Create creates a new user with a freshly generated bearer token and stores its SHA-256 hash.
func (r *UserRepository) Create(ctx context.Context, name string) (*model.UserWithToken, error) {
	trimmed := strings.TrimSpace(name)
	uc := model.UserCreate{Name: trimmed}
	if err := uc.Validate(); err != nil {
		return nil, Validation(err.Error())
	}

	token, err := generateBearerToken()
	if err != nil {
		return nil, err
	}
	res, err := r.db.ExecContext(
		ctx,
		"INSERT INTO users (name, token_hash) VALUES (?, ?)",
		trimmed, auth.TokenHash(token),
	)
	if err != nil {
		return nil, fmt.Errorf("insert user: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("user last insert id: %w", err)
	}
	u, err := r.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	return &model.UserWithToken{
		User:  *u,
		Token: token,
	}, nil
}

// RotateToken replaces a user's bearer token hash with a newly generated token.
// If defaultUserID > 0 and userID == defaultUserID, returns ErrConflict (matching Python route policy).
func (r *UserRepository) RotateToken(ctx context.Context, userID, defaultUserID int64) (*model.UserWithToken, error) {
	if defaultUserID > 0 && userID == defaultUserID {
		return nil, Conflict("The default user authenticates with NT_BEARER_TOKEN; rotate that instead")
	}
	token, err := generateBearerToken()
	if err != nil {
		return nil, err
	}
	res, err := r.db.ExecContext(
		ctx,
		"UPDATE users SET token_hash = ?, updated_at = datetime('now') WHERE id = ?",
		auth.TokenHash(token), userID,
	)
	if err != nil {
		return nil, fmt.Errorf("rotate user token %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("rotate user token rows affected: %w", err)
	}
	if n == 0 {
		return nil, NotFound("User not found")
	}
	u, err := r.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &model.UserWithToken{
		User:  *u,
		Token: token,
	}, nil
}

// Delete removes a user by ID.
func (r *UserRepository) Delete(ctx context.Context, userID int64) error {
	res, err := r.db.ExecContext(ctx, "DELETE FROM users WHERE id = ?", userID)
	if err != nil {
		return fmt.Errorf("delete user %d: %w", userID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete user rows affected: %w", err)
	}
	if n == 0 {
		return NotFound("User not found")
	}
	return nil
}

func scanUser(sc rowScanner) (*model.User, error) {
	var u model.User
	var createdRaw, updatedRaw string
	if err := sc.Scan(&u.ID, &u.Name, &createdRaw, &updatedRaw); err != nil {
		return nil, err
	}
	u.CreatedAt = model.FormatSQLiteTimestamp(createdRaw)
	u.UpdatedAt = model.FormatSQLiteTimestamp(updatedRaw)
	return &u, nil
}
