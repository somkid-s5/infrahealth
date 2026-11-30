package servicechecks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type goldenExpectation struct {
	Status  HealthStatus `json:"status"`
	Runtime string       `json:"runtime"`
	State   string       `json:"state"`
	Health  string       `json:"health"`
}

func TestServiceChecksGoldenFixtures(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "servicechecks", "golden_expectations.json"))
	if err != nil {
		t.Fatal(err)
	}
	expectations := map[string]goldenExpectation{}
	if err := json.Unmarshal(body, &expectations); err != nil {
		t.Fatal(err)
	}
	webLogicExpectation := expectations["weblogic_healthy.json"]
	webLogicResult := AssessWebLogic(context.Background(), validWebLogicConfig(), HTTPGetterFunc(func(context.Context, HTTPRequest) (HTTPResponse, error) {
		return HTTPResponse{StatusCode: 200, Body: testFixture(t, "weblogic_healthy.json")}, nil
	}))
	if webLogicResult.Status != webLogicExpectation.Status || webLogicResult.Measurements["runtime"] != webLogicExpectation.Runtime || webLogicResult.Measurements["state"] != webLogicExpectation.State || webLogicResult.Measurements["health"] != webLogicExpectation.Health {
		t.Fatalf("WebLogic golden mismatch: %+v", webLogicResult)
	}

}
