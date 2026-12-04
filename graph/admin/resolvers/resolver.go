package resolver

import (
	"github.com/Toflex/directory_v2/cmd/http/runtime"
)

//go:generate go run github.com/99designs/gqlgen generate --config ../../../gqlgen.admin.yml

// This file will not be regenerated automatically.
//
// It serves as dependency injection for your app, add any dependencies you require
// here.

type Resolver struct {
	Services *runtime.RegisteredService
}
