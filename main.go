package main

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"time"

	"github.com/gorilla/sessions"

	"github.com/clwei/simple-enroll/controllers"
	"github.com/clwei/simple-enroll/models"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	_ "github.com/lib/pq"
	"github.com/spf13/viper"
)

func initDB() {
	dir, _ := filepath.Abs(filepath.Dir(os.Args[0]))
	viper.SetConfigName("config")
	viper.AddConfigPath(dir)
	viper.AddConfigPath(".")
	if err := viper.ReadInConfig(); err != nil {
		var defaultConfig = []byte(`
app:
	port: 1323
db:
	type: 'postgres'
	host: 'localhost'
	port: 5432
	user: 'simpleenroll'
	passwd: 'simpleenroll'
	database: 'enroll'
`)
		viper.ReadConfig(bytes.NewBuffer(defaultConfig))
	}
	connStr := fmt.Sprintf("%s://%s:%s@%s:%d/%s",
		viper.GetString("db.type"),
		viper.GetString("db.user"),
		viper.GetString("db.passwd"),
		viper.GetString("db.host"),
		viper.GetInt("db.port"),
		viper.GetString("db.database"),
	)
	controllers.InitDBConnection(connStr)
}

func main() {
	initDB()

	gob.Register(models.User{})

	e := echo.New()
	e.Renderer = newRenderer(false)
	// e.Renderer = renderer.Renderer{Debug: true}
	e.HTTPErrorHandler = customHTTPErrorHandler
	//e.Use(middleware.Logger())
	e.Use(middleware.RequestLoggerWithConfig(middleware.RequestLoggerConfig{
		LogStatus:   true,
		LogMethod:   true,
		LogURI:      true,
		LogRemoteIP: true,
		LogValuesFunc: func(c *echo.Context, v middleware.RequestLoggerValues) error {
			fmt.Printf("%v %v %v %v - %v\n", v.StartTime.Format(time.RFC3339), v.Status, v.Method, v.URI, v.RemoteIP)
			return nil
		},
	}))
	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete},
	}))
	e.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
		TokenLookup: "form:csrfmiddlewaretoken",
	}))
	e.Use(controllers.SessionMiddleware(sessions.NewCookieStore([]byte("super-secret-secret"))))
	// Static Assets
	e.Static("/static", "static")

	registerControllerRoutes(e)
	e.GET("/", func(c *echo.Context) error {
		return c.Redirect(http.StatusMovedPermanently, "task/")
	})
	if err := e.Start(fmt.Sprintf(":%d", viper.GetInt("app.port"))); err != nil {
		e.Logger.Error(err.Error())
		os.Exit(1)
	}
}
