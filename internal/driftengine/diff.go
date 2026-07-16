package driftengine

import "strings"

// unifiedDiff produit un diff ligne-à-ligne lisible entre deux textes, calculé
// via LCS. Les entrées attendues sont les formes JSON *canoniques* (pretty),
// de sorte que le diff soit sémantique et non un artefact de formatage.
//
// Format : en-tête "--- <fromLabel>" / "+++ <toLabel>", puis lignes préfixées
// par ' ' (contexte), '-' (retiré) ou '+' (ajouté). Les documents de policy/CORS
// sont petits : on émet le diff complet sans découpage en hunks, ce qui reste
// parfaitement lisible dans l'UI.
func unifiedDiff(from, to, fromLabel, toLabel string) string {
	a := splitLines(from)
	b := splitLines(to)

	// Table LCS.
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] >= lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}

	var out strings.Builder
	out.WriteString("--- " + fromLabel + "\n")
	out.WriteString("+++ " + toLabel + "\n")

	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			out.WriteString("  " + a[i] + "\n")
			i++
			j++
		case lcs[i+1][j] >= lcs[i][j+1]:
			out.WriteString("- " + a[i] + "\n")
			i++
		default:
			out.WriteString("+ " + b[j] + "\n")
			j++
		}
	}
	for ; i < n; i++ {
		out.WriteString("- " + a[i] + "\n")
	}
	for ; j < m; j++ {
		out.WriteString("+ " + b[j] + "\n")
	}
	return out.String()
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}
