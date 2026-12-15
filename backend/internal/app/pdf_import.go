package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var pdfExpenseRow = regexp.MustCompile(`^(\d{2}/\d{2}(?:/\d{4})?|\d{4}-\d{2}-\d{2})[ \t]+(.+?)[ \t]+(?:R\$[ \t]*)?([0-9][0-9.,]*)$`)

func readPDFExpenses(ctx context.Context, data []byte, year string) (csvReview, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-enc", "UTF-8", "-f", "1", "-l", "100", "-", "-")
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.StdoutPipe()
	if err != nil {
		return csvReview{}, err
	}
	if err := cmd.Start(); err != nil {
		return csvReview{}, errors.New("A leitura de PDF precisa de pdftotext instalado no servidor.")
	}
	const maxText = 2 << 20
	content, err := io.ReadAll(io.LimitReader(output, maxText+1))
	if len(content) > maxText {
		cancel()
	}
	waitErr := cmd.Wait()
	if err != nil || waitErr != nil || len(content) > maxText || bytes.Count(content, []byte{'\f'}) >= 100 {
		return csvReview{}, errors.New("Não foi possível extrair um PDF de texto de menos de 100 páginas.")
	}
	var csvData bytes.Buffer
	writer := csv.NewWriter(&csvData)
	for _, raw := range strings.Split(string(content), "\n") {
		line := strings.TrimSpace(raw)
		fields := pdfExpenseRow.FindStringSubmatch(line)
		if fields == nil {
			continue
		}
		if err := writer.Write([]string{fields[1], strings.TrimSpace(fields[2]), fields[3]}); err != nil {
			return csvReview{}, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return csvReview{}, err
	}
	if csvData.Len() == 0 {
		return csvReview{}, errors.New("Nenhuma linha reconhecida. Use um PDF textual com data, estabelecimento e valor na mesma linha, ou importe o CSV.")
	}
	return expenseCSV(csvData.Bytes(), year)
}
