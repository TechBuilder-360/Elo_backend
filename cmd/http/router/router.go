package router

import (
	"context"
	"net/http"
	"runtime/debug"
	"strings"

	stderrors "errors"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/Toflex/directory_v2/cmd/http/runtime"
	"github.com/Toflex/directory_v2/database/database"
	biz "github.com/Toflex/directory_v2/ent/business"
	"github.com/Toflex/directory_v2/ent/manager"
	"github.com/Toflex/directory_v2/ent/user"
	admingenerated "github.com/Toflex/directory_v2/graph/admin/generated"
	adminmodel "github.com/Toflex/directory_v2/graph/admin/model"
	adminresolver "github.com/Toflex/directory_v2/graph/admin/resolvers"
	"github.com/Toflex/directory_v2/graph/generated"
	"github.com/Toflex/directory_v2/graph/model"
	resolver "github.com/Toflex/directory_v2/graph/resolvers"
	"github.com/Toflex/directory_v2/internal/authentication"
	"github.com/Toflex/directory_v2/middlewares"
	rbac "github.com/Toflex/directory_v2/pkg/RBAC"
	"github.com/Toflex/directory_v2/pkg/configuration"
	"github.com/Toflex/directory_v2/pkg/errors"
	apperrors "github.com/Toflex/directory_v2/pkg/errors"
	"github.com/Toflex/directory_v2/pkg/log"
	"github.com/Toflex/directory_v2/pkg/providers/dojah"
	"github.com/Toflex/directory_v2/pkg/providers/maplerad"
	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"github.com/hibiken/asynqmon"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/gqlerror"
)

type asynqMonitorConfig struct {
	RedisURL      string `env:"REDIS_URL"`
	RedisDB       int    `env:"REDIS_DB"`
	RedisPassword string `env:"REDIS_PASSWORD"`
}

func authUserDirective(a authentication.IService) func(ctx context.Context, obj any, next graphql.Resolver) (res any, err error) {
	return func(ctx context.Context, obj any, next graphql.Resolver) (res any, err error) {
		logger := log.LoggerInContext(ctx)
		opCtx := graphql.GetOperationContext(ctx)
		authHeader := opCtx.Headers.Get("Authorization")

		token, err := middlewares.ExtractBearerToken(authHeader)
		if err != nil {
			logger.WithError(err).Error("failed to extract token from Authorization header")
			return nil, gqlerror.Errorf("unauthorized")
		}

		userID, valid := a.VerifyJWT(ctx, token)
		if !valid || userID == "" {
			logger.Error("unable to validate jwt token")
			return nil, gqlerror.Errorf("unauthorized")
		}

		usr, err := database.DBInstance().User.Query().Where(user.IDEQ(userID)).WithOwner().First(ctx)
		if err != nil || usr == nil {
			logger.WithError(err).WithField("user_id", userID).Error("failed to fetch user")
			return nil, gqlerror.Errorf("unauthorized")
		}

		ctx = context.WithValue(ctx, middlewares.UserContextKey, usr)
		return next(ctx)
	}
}

func authBusinessDirective(a authentication.IService) func(ctx context.Context, obj any, next graphql.Resolver) (res any, err error) {
	return func(ctx context.Context, obj any, next graphql.Resolver) (res any, err error) {
		logger := log.LoggerInContext(ctx)
		opCtx := graphql.GetOperationContext(ctx)
		authHeader := opCtx.Headers.Get("Authorization")
		businessID := opCtx.Headers.Get("x-business-id")

		if businessID == "" {
			logger.Error("business ID missing in request header")
			return false, errors.New(errors.ErrUnauthorized, string(errors.ErrUnauthorized))
		}

		token, err := middlewares.ExtractBearerToken(authHeader)
		if err != nil {
			logger.WithError(err).Error("failed to extract token from Authorization header")
			return nil, gqlerror.Errorf("unauthorized")
		}

		userID, valid := a.VerifyJWT(ctx, token)
		if !valid || userID == "" {
			logger.Error("unable to validate jwt token")
			return nil, gqlerror.Errorf("unauthorized")
		}

		usr, err := database.DBInstance().User.Query().Where(user.IDEQ(userID)).First(ctx)
		if err != nil || usr == nil {
			logger.WithError(err).WithField("user_id", userID).Error("failed to fetch user")
			return nil, gqlerror.Errorf("unauthorized")
		}

		if !usr.Verified {
			logger.WithError(err).WithFields(map[string]interface{}{"user_id": usr.ID, "is_verified": usr.Verified}).Error("user is not verified")
			return false, errors.New(errors.ErrFailed, "user is not verified")
		}

		b, err := database.DBInstance().Business.Query().Where(biz.IDEQ(businessID), biz.HasManagesWith(manager.UserID(usr.ID))).WithOwner().First(ctx)
		if err != nil || b == nil {
			logger.WithError(err).WithField("business_id", businessID).Error("failed to fetch business")
			return nil, gqlerror.Errorf("unauthorized")
		}

		ctx = context.WithValue(ctx, middlewares.UserContextKey, usr)
		ctx = context.WithValue(ctx, middlewares.BusinessContextKey, b)

		return next(ctx)
	}
}

func enforceHasRole(
	ctx context.Context,
	a authentication.IService,
	next graphql.Resolver,
	role string,
) (res any, err error) {
	logger := log.LoggerInContext(ctx)
	opCtx := graphql.GetOperationContext(ctx)
	authHeader := opCtx.Headers.Get("Authorization")
	businessHeader := opCtx.Headers.Get("x-business-id")

	if businessHeader == "" {
		logger.Error("business ID missing in request header")
		return false, errors.New(errors.ErrUnauthorized, string(errors.ErrUnauthorized))
	}

	token, err := middlewares.ExtractBearerToken(authHeader)
	if err != nil {
		logger.WithError(err).Error("failed to extract token from Authorization header")
		return false, gqlerror.Errorf("unauthorized")
	}

	userID, valid := a.VerifyJWT(ctx, token)
	if !valid || userID == "" {
		logger.Error("unable to validate jwt token")
		return false, gqlerror.Errorf("unauthorized")
	}

	usr, err := database.DBInstance().User.Query().Where(user.IDEQ(userID)).First(ctx)
	if err != nil || usr == nil {
		logger.WithError(err).WithField("user_id", userID).Error("failed to fetch user")
		return false, gqlerror.Errorf("unauthorized")
	}

	if !usr.Verified {
		logger.WithError(err).WithFields(map[string]interface{}{"user_id": usr.ID, "is_verified": usr.Verified}).Error("user is not verified")
		return false, errors.New(errors.ErrFailed, "user is not verified")
	}

	b, err := database.DBInstance().Business.Query().Where(biz.IDEQ(businessHeader), biz.HasManagesWith(manager.UserID(usr.ID))).WithOwner().First(ctx)
	if err != nil || b == nil {
		logger.WithError(err).WithField("business_id", businessHeader).Error("failed to fetch business")
		return false, gqlerror.Errorf("unauthorized")
	}

	managerEntity, err := database.DBInstance().Manager.Query().
		Where(manager.HasUserWith(user.IDEQ(usr.ID)), manager.HasBusinessWith(biz.IDEQ(b.ID))).WithRole().Only(ctx)
	if err != nil {
		logger.WithError(err).Error("failed to fetch manager from db")
		return false, errors.New(errors.ErrFailed, "request failed")
	}

	if managerEntity == nil {
		return false, errors.New(errors.ErrUnauthorized, "unauthorized")
	}

	userRole := managerEntity.Edges.Role.Name

	if strings.EqualFold(userRole, rbac.SuperAdminRole.ToString()) ||
		!strings.EqualFold(userRole, role) {
		return false, errors.New(errors.ErrUnauthorized, "unauthorized")
	}

	ctx = context.WithValue(ctx, middlewares.UserContextKey, usr)
	ctx = context.WithValue(ctx, middlewares.BusinessContextKey, b)
	ctx = context.WithValue(ctx, middlewares.RoleContextKey, userRole)
	return next(ctx)
}

func hasRoleDirective(a authentication.IService) func(
	ctx context.Context,
	obj any,
	next graphql.Resolver,
	role model.Role0,
) (res any, err error) {
	return func(
		ctx context.Context,
		obj any,
		next graphql.Resolver,
		role model.Role0,
	) (res any, err error) {
		return enforceHasRole(ctx, a, next, string(role))
	}
}

func adminHasRoleDirective(a authentication.IService) func(
	ctx context.Context,
	obj any,
	next graphql.Resolver,
	role adminmodel.Role,
) (res any, err error) {
	return func(
		ctx context.Context,
		obj any,
		next graphql.Resolver,
		role adminmodel.Role,
	) (res any, err error) {
		return enforceHasRole(ctx, a, next, string(role))
	}
}

func newGQLHandler(schema graphql.ExecutableSchema, label string) *handler.Server {
	gqlHandler := handler.New(schema)

	gqlHandler.AddTransport(transport.Options{})
	gqlHandler.AddTransport(transport.GET{})
	gqlHandler.AddTransport(transport.POST{})

	gqlHandler.SetQueryCache(lru.New[*ast.QueryDocument](1000))

	gqlHandler.Use(extension.Introspection{})
	gqlHandler.Use(extension.AutomaticPersistedQuery{
		Cache: lru.New[string](100),
	})

	gqlHandler.SetRecoverFunc(func(ctx context.Context, err interface{}) error {
		log.WithError(err).WithField("trace", debug.Stack()).Error("%s panic recovered", label)
		return gqlerror.Errorf("internal server error")
	})

	gqlHandler.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		var safe *apperrors.SafeError
		if stderrors.As(err, &safe) {
			log.WithError(safe).Error("%s error presenter", label)
			return &gqlerror.Error{
				Message: apperrors.SanitizeMessage(safe.Message),
				Extensions: map[string]any{
					"code": string(safe.Code),
				},
			}
		}

		var gqlErr *gqlerror.Error
		if stderrors.As(err, &gqlErr) {
			log.WithError(gqlErr).Error("%s error presenter", label)
			return &gqlerror.Error{
				Message: apperrors.SanitizeMessage(gqlErr.Message),
				Extensions: map[string]any{
					"code": string(errors.ErrFailed),
				},
			}
		}

		log.WithError(err).Error("%s error presenter", label)
		if apperrors.IsDBError(err) {
			return &gqlerror.Error{
				Message: "request failed",
				Extensions: map[string]any{
					"code": string(errors.ErrFailed),
				},
			}
		}

		res := graphql.DefaultErrorPresenter(ctx, err)
		if res != nil && apperrors.IsDBErrorMessage(res.Message) {
			res.Message = "request failed"
		}
		return res
	})

	return gqlHandler
}

func registerGQLRoute(engine *gin.Engine, basicAuth gin.HandlerFunc, services *runtime.RegisteredService) {
	resolverStruct := resolver.Resolver{
		Services: services,
	}

	c := generated.Config{Resolvers: &resolverStruct}

	c.Directives.AuthUser = authUserDirective(services.AuthenticationService)
	c.Directives.AuthBusiness = authBusinessDirective(services.AuthenticationService)
	c.Directives.HasRole = hasRoleDirective(services.AuthenticationService)

	gqlHandler := newGQLHandler(generated.NewExecutableSchema(c), "GraphQL")
	playgroundHandler := playground.Handler("API GraphQL playground", "/api")

	// GraphQL endpoint
	engine.POST("/api", func(c *gin.Context) {
		ctx := log.SetLoggerInContext(c.Request.Context())
		gqlHandler.ServeHTTP(c.Writer, c.Request.WithContext(ctx))
	})

	// GraphQL Playground
	engine.GET("/api", basicAuth, func(c *gin.Context) {
		playgroundHandler.ServeHTTP(c.Writer, c.Request)
	})
}

func registerAdminGQLRoute(engine *gin.Engine, basicAuth gin.HandlerFunc, services *runtime.RegisteredService) {
	resolverStruct := adminresolver.Resolver{
		Services: services,
	}

	c := admingenerated.Config{Resolvers: &resolverStruct}
	c.Directives.HasRole = adminHasRoleDirective(services.AuthenticationService)

	adminGqlHandler := newGQLHandler(admingenerated.NewExecutableSchema(c), "Admin GraphQL")
	adminPlaygroundHandler := playground.Handler("Admin API GraphQL playground", "/admin/api")

	// Admin GraphQL endpoint
	engine.POST("/admin/api", func(c *gin.Context) {
		ctx := log.SetLoggerInContext(c.Request.Context())
		adminGqlHandler.ServeHTTP(c.Writer, c.Request.WithContext(ctx))
	})

	// Admin GraphQL Playground
	engine.GET("/admin/api", basicAuth, func(c *gin.Context) {
		adminPlaygroundHandler.ServeHTTP(c.Writer, c.Request)
	})
}

func initalizeGQLRoute(engine *gin.Engine, basicAuth gin.HandlerFunc) {
	registerGQLRoute(engine, basicAuth, runtime.NewService(runtime.GetInjector()))
}

func initializeAdminGQLRoute(engine *gin.Engine, basicAuth gin.HandlerFunc) {
	registerAdminGQLRoute(engine, basicAuth, runtime.NewService(runtime.GetInjector()))
}

func InitializeRoutes(engine *gin.Engine) {
	engine.GET("/", func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusOK, gin.H{
			"message": "ELO 👋🏾",
		})
	})

	engine.GET("/health", func(c *gin.Context) {
		c.AbortWithStatusJSON(http.StatusOK, gin.H{
			"message": "Server is up 🚀",
		})
	})

	basicAuth := gin.BasicAuth(gin.Accounts{
		configuration.Instance.BasicUsername: configuration.Instance.BasicPassword,
	})

	initializeRestAPI(engine)
	initalizeGQLRoute(engine, basicAuth)
	initializeAdminGQLRoute(engine, basicAuth)
	initializeAsynqServer(engine, basicAuth)
}

func initializeAsynqServer(engine *gin.Engine, basicAuth gin.HandlerFunc) {
	monitorConf := &asynqMonitorConfig{}
	configuration.Load(monitorConf)

	parsedOpt, err := asynq.ParseRedisURI(monitorConf.RedisURL)
	if err != nil {
		log.WithError(err).Error("failed to parse REDIS_URL for asynq monitor")
	}

	monitorHandler := asynqmon.New(asynqmon.Options{
		RootPath:     "/monitoring",
		RedisConnOpt: parsedOpt,
	})

	engine.Any(monitorHandler.RootPath(), basicAuth, gin.WrapH(monitorHandler))
	engine.Any(monitorHandler.RootPath()+"/*path", basicAuth, gin.WrapH(monitorHandler))
}

func initializeRestAPI(engine *gin.Engine) {
	var (
		// verificationController = verification.NewVerificationController(verification.NewService())
		dojahController    = dojah.New(runtime.GetInjector())
		mapleradController = maplerad.New(runtime.GetInjector())
	)

	// ****************************************
	// ********* Verification Route ***********
	// ****************************************
	// verificationController.RegisterRoutes(engine)

	// ****************************************
	// ********* Dojah Route ***********
	// ****************************************
	dojahController.RegisterRoutes(engine)

	// ****************************************
	// ********* Maplerad Route ***********
	// ****************************************
	mapleradController.RegisterRoutes(engine)

}
