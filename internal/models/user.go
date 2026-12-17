package models

// Роли пользователя. Значения совпадают с enum UserRole в protoCinemaService.
const (
	RoleUser  int32 = 1
	RoleAdmin int32 = 2
)

// User — пользователь кинотеатра.
type User struct {
	ID    int64
	Name  string
	Email string
	Phone string
	// Хеш пароля никогда не должен попасть в кэш или ответ, поэтому json:"-".
	Password string `json:"-"`
	Age      int32
	Role     int32
}
