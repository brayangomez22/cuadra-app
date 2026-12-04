package domain

import (
	"strings"
	"time"
)

// Bogota is where the export's dates are shown (Colombia has no daylight
// saving time, as in internal/kernel/calendar).
var Bogota = time.FixedZone("America/Bogota", -5*3600)

// ReadmeName is the name in the ZIP of the file that explains it.
const ReadmeName = "LEEME.txt"

// Readme is the text that explains the export to its owner, in Spanish.
func Readme(generatedAt time.Time) string {
	return strings.Join([]string{
		"Exportación de los datos de su empresa en Cuadra",
		"Generada el " + generatedAt.In(Bogota).Format("2006-01-02 15:04") + " (hora de Colombia).",
		"",
		"tablas/: un archivo CSV por cada tipo de dato (productos, ventas, clientes, inventario, caja...),",
		"separado por comas, en UTF-8 y con los nombres de las columnas en la primera fila. Los montos y",
		"las cantidades usan punto decimal; las fechas están en UTC.",
		"",
		"documentos/: el XML y el PDF de cada factura y nota electrónica, con el ID del",
		"documento (columna id de tablas/electronic_documents.csv) como nombre.",
		"",
		"No incluye contraseñas, sesiones, enlaces de invitación ni el token de su proveedor tecnológico.",
		"",
		"Conserve sus documentos electrónicos: la ley le obliga a guardarlos aunque cierre su cuenta.",
		"",
	}, "\r\n")
}
