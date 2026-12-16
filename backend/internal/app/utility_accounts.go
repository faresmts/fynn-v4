package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
)

type utilityCredentialFile struct {
	OwnerID     int64 `json:"owner_id"`
	HouseholdID int64 `json:"household_id"`
	Water       struct {
		Enrollment string `json:"enrollment"`
		CPF        string `json:"cpf"`
	} `json:"water"`
	Power struct {
		Email string `json:"email"`
	} `json:"power"`
	Internet struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"internet"`
}

func (a *App) utilityAccountAccess(w http.ResponseWriter, r *http.Request, u User) {
	const unavailable = "Dados de acesso indisponíveis para esta conta."
	service := r.PathValue("service")
	if !a.Secure || a.Demo || (service != "water" && service != "power" && service != "internet") {
		fail(w, http.StatusNotFound, unavailable)
		return
	}
	path := os.Getenv("MF_UTILITY_CREDENTIALS_FILE")
	if path == "" {
		path = "/etc/meu-financeiro-contas.json"
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		fail(w, http.StatusNotFound, unavailable)
		return
	}
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "Não foi possível carregar os dados de acesso.")
		return
	}
	defer file.Close()
	var data utilityCredentialFile
	if err := json.NewDecoder(io.LimitReader(file, 16<<10)).Decode(&data); err != nil {
		fail(w, http.StatusServiceUnavailable, "Não foi possível carregar os dados de acesso.")
		return
	}
	if u.ID != data.OwnerID || u.HouseholdID != data.HouseholdID {
		fail(w, http.StatusNotFound, unavailable)
		return
	}
	switch service {
	case "water":
		reply(w, http.StatusOK, data.Water)
	case "power":
		reply(w, http.StatusOK, data.Power)
	case "internet":
		reply(w, http.StatusOK, data.Internet)
	}
}
