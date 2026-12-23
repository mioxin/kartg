package service

import (
	"context"
	"testing"

	"github.com/mioxin/kartg/api/proto"
	"github.com/mioxin/kartg/internal/models"
	repository "github.com/mioxin/kartg/internal/repository/gorm"
	"github.com/stretchr/testify/suite"
	"gorm.io/gorm"
)

type AuthServiceSuite struct {
	suite.Suite
	db      *gorm.DB
	auth    *AuthServiceServer
	context context.Context
}

func (s *AuthServiceSuite) SetupTest() {
	s.db = setupTestDB(s.T())
	s.auth = NewAuthServiceServer(AuthConfig{
		Users:      repository.New(s.db),
		JWTSecret:  "test-secret-key-longer-than-32-characters",
		TokenHours: 24,
	})
	s.context = context.Background()
}

func (s *AuthServiceSuite) TestLogin() {
	user := models.User{
		Username: "suite-user",
		Password: "$2a$10$placeholder-placeholder-placeholder-placeholder",
		FullName: "Suite User",
		Role:     "user",
	}
	s.Require().NoError(s.db.Create(&user).Error)

	cases := []struct {
		name     string
		username string
		password string
		wantErr  bool
	}{
		{name: "user not found", username: "missing", password: "password", wantErr: true},
		{name: "empty username", username: "", password: "password", wantErr: true},
	}

	for _, tt := range cases {
		s.Run(tt.name, func() {
			response, err := s.auth.Login(s.context, &proto.LoginRequest{
				Username: tt.username,
				Password: tt.password,
			})

			if tt.wantErr {
				s.Error(err)
				s.Nil(response)
				return
			}

			s.Require().NoError(err)
			s.NotNil(response)
		})
	}
}

func (s *AuthServiceSuite) TestValidateToken() {
	user := models.User{
		Username: "suite-token-user",
		FullName: "Suite Token User",
		Role:     "user",
	}
	s.Require().NoError(s.db.Create(&user).Error)

	token, err := s.auth.generateToken(user)
	s.Require().NoError(err)

	claims, err := s.auth.ValidateToken(s.T().Context(), token)
	s.Require().NoError(err)
	s.Equal(user.Username, claims["username"])

	_, err = s.auth.ValidateToken(s.T().Context(), "invalid.token.here")
	s.Error(err)
}

func TestAuthServiceSuite(t *testing.T) {
	suite.Run(t, new(AuthServiceSuite))
}
