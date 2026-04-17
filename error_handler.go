package main

import (
	"fmt"
	"net/http"

	"github.com/clwei/simple-enroll/controllers"
	"github.com/flosch/pongo2"
	"github.com/labstack/echo/v5"
)

func customHTTPErrorHandler(c *echo.Context, err error) {
	he, ok := err.(*echo.HTTPError)
	if ok {
		if he.Unwrap() != nil {
			err = fmt.Errorf("%v, %v", err, he.Unwrap())
		}
	} else {
		he = &echo.HTTPError{
			Code:    http.StatusInternalServerError,
			Message: http.StatusText(http.StatusInternalServerError),
		}
	}

	// Send response
	resp, _ := echo.UnwrapResponse(c.Response())
	if resp != nil && !resp.Committed {
		if c.Request().Method == http.MethodHead { // Issue #608
			err = c.NoContent(he.Code)
		} else {
			message := he.Message
			msg := fmt.Sprintf("噢噢！系統發生了一點錯誤！\n代碼：%d\n訊息：%s", he.Code, message)
			controllers.AddAlertFlash(c, controllers.AlertDanger, msg)
			err = c.Render(he.Code, "error.html", pongo2.Context{})
		}
	}
}
