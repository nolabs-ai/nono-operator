package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	baseURL := os.Getenv("MODELS_BASE_URL")
	token := os.Getenv("MODELS_TOKEN")
	if baseURL == "" || token == "" {
		log.Fatal("the models proxy is unavailable; invoke list-models through nono's tool shim")
	}
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+"/v1/models", nil)
	if err != nil {
		log.Fatal("invalid models proxy URL")
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Do(request)
	if err != nil {
		log.Fatal("the models proxy request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		log.Fatalf("the models endpoint returned HTTP %d", response.StatusCode)
	}

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		log.Fatal("the models endpoint returned invalid JSON")
	}
	for _, model := range result.Data {
		fmt.Println(model.ID)
	}
}
