# Cierre de cuenta y exportación de datos

Qué pasa cuando el dueño de una empresa pide sus datos o cierra su cuenta (T49), y qué hacer ante una consulta o un problema. Las decisiones están en `docs/decisiones.md` (2026-11-23).

## Exportación de los datos

- **Quién:** solo el dueño (`data:export`), también mientras la cuenta se cierra.
- **Qué trae:** un ZIP con `LEEME.txt`, un CSV por tabla con datos de la empresa (`tablas/`) y el XML y el PDF de cada documento electrónico (`documentos/`). **No trae** contraseñas, sesiones, enlaces de invitación o de restablecimiento ni el token del proveedor tecnológico (`dataexport/domain/contents.go`).
- **Cómo:** `POST /api/v1/data-exports` encola el trabajo `dataexport.run`, que lee todo en una sola instantánea de la base (`REPEATABLE READ`) y guarda el ZIP en partes de 8 MiB (`data_export_chunks`). Tiene 3 intentos de 30 minutos; si el último falla, la exportación queda `failed` y el dueño puede pedir otra.
- **Descarga:** un enlace firmado que vale 15 minutos (`POST /data-exports/{id}/link`). El ZIP se puede descargar durante **7 días**; a las 4:15 (Bogotá) `dataexport.purge_expired` borra las partes de las vencidas.
- **Una tabla nueva** que nadie clasificó queda fuera de la exportación y lo avisan el log `tables left out of a data export` y la métrica `cuadra.dataexport.unclassified_tables`. El CI lo impide antes: un test recorre el esquema. Si aparece en producción, clasifique la tabla y despliegue.

## Cierre de la cuenta

1. **El dueño lo pide** (`POST /api/v1/tenant/closure`) escribiendo el nombre de la empresa y su contraseña. La empresa queda `closing` con `purge_after` = ahora + **30 días**.
2. **Durante la gracia** solo entra el dueño, y solo para `/me`, exportar y cancelar (`x-allowed-while-closing` en el contrato); lo demás responde 403 `account_closing`. Los otros usuarios pierden el acceso en su siguiente request, porque cada request revisa el estado de la empresa.
3. **Cancelar** (`DELETE /api/v1/tenant/closure`) la deja `active` con todos sus datos y usuarios.
4. **Borrado definitivo:** a las 5:00 (Bogotá), `identity.purge_closed_tenants` busca las empresas con la gracia vencida (`due_tenant_closures`) y borra cada una con `purge_closed_tenant`, que corre como el rol `demo_purge`: todas las filas de toda tabla con `tenant_id`, **incluidos los documentos electrónicos**, y la fila de la empresa. Una tabla nueva no pide cambiar la función.
5. **Registro:** cada borrado deja una fila en `tenant_purges` (ID de la empresa y de quien pidió el cierre, fechas y filas borradas por tabla; sin nombre ni NIT). La app no la lee; se consulta con el rol de migraciones.

Una empresa de demostración no se puede cerrar (se reinicia cada noche), y una suspendida tampoco: suspender es otro estado (por ejemplo, por falta de pago) y nunca borra.

## Lo que el comerciante debe saber

- **Sus facturas son suyas de conservar.** La ley obliga al comerciante a guardar sus documentos electrónicos, aunque cierre la cuenta. Por eso la exportación los entrega y el `LEEME.txt` lo recuerda. Cuadra los borra al terminar la gracia (pendiente de confirmar con el abogado, P195).
- **Backups:** lo borrado sigue en los backups de PostgreSQL hasta que estos vencen según su retención (T48, P197). Restaurar un backup después de un borrado **no** debe devolver la empresa a producción: una restauración se hace en un servidor aparte.

## Consultas frecuentes

| Situación | Qué hacer |
|---|---|
| «Pedí el cierre por error» | Que el dueño entre y cancele. Si ya pasó la gracia, los datos no se recuperan (solo los backups, en un servidor aparte, y solo para entregárselos). |
| «No puedo entrar, dice que la empresa está suspendida» | Si es un empleado y la empresa está en cierre, es lo esperado: debe hablar con el dueño. |
| «Mi exportación falló» | Revise el log `data export failed` con su `export_id` en Loki y la traza `dataexport.RunExport`. Que el dueño pida otra. |
| «El enlace de descarga venció» | Vale 15 minutos; que pida otro desde la app. El ZIP sigue disponible 7 días. |
| Un titular pide saber si sus datos se borraron | Busque la empresa en `tenant_purges` por su ID. |
