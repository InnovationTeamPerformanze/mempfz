# Runbook: desplegar MemPFZ Cloud en Easypanel (DOC-2)

Requisitos: VPS con Easypanel (≥ 2 vCPU / 2 GB / 20 GB), subdominio `mempfz.<dominio>` apuntando al VPS y un bucket S3-compatible para backups.

Todos los secretos se generan con `openssl rand -hex 32` y se guardan en el gestor de secretos. Nunca los pegues en tickets ni chats.

## 1. Postgres

1. **Create Project** → nombre `mempfz`.
2. **+ Service → Postgres**:
   - Nombre: `postgres`
   - Imagen: `postgres:16` (o superior)
   - Base de datos: `mempfz_cloud`
   - Usuario administrador: `pgadmin`
   - Contraseña: ≥ 32 caracteres, guardada en el gestor de secretos.
3. **Antes del primer arranque de la app**, ejecuta `deploy/sql/harden.sql` desde la consola del servicio Postgres (o con `psql` por la red interna). Antes sustituye `<contraseña ≥32>` por la contraseña del rol `mempfz_app` (nueva, también en el gestor de secretos):
   ```sql
   create role mempfz_app login password '<contraseña ≥32>' nosuperuser nocreatedb nocreaterole;
   alter database mempfz_cloud owner to mempfz_app;
   \c mempfz_cloud
   alter schema public owner to mempfz_app;
   revoke create on schema public from public;
   ```
4. **Sin puerto público.** Anota el **host interno** de la pestaña de credenciales (lo usarás en `MEMPFZ_DATABASE_URL`).
5. **Backups**: activa backup diario al bucket S3 con **retención de 14 días**.

## 2. App `mempfz-cloud`

1. **+ Service → App**, origen **imagen** `ghcr.io/innovationteamperformanze/mempfz:<versión>`. **Nunca `:latest`**: fija siempre una versión. Si el registro es privado, configura las credenciales en Easypanel.
2. Comando: el de la imagen (`mempfz cloud serve`). No lo cambies.
3. Variables de entorno:

| Variable | Valor | Secreto |
|---|---|---|
| `MEMPFZ_DATABASE_URL` | `postgres://mempfz_app:<pwd-urlencoded>@<host-interno>:5432/mempfz_cloud?sslmode=disable` | Sí |
| `MEMPFZ_JWT_SECRET` | `openssl rand -hex 32` | Sí |
| `MEMPFZ_CLOUD_TOKEN_PEPPER` | `openssl rand -hex 32` (distinto del anterior) | Sí |
| `MEMPFZ_CLOUD_TOKEN` | `openssl rand -hex 32`. Token de emergencia; no se reparte | Sí |
| `MEMPFZ_CLOUD_ADMIN` | `openssl rand -hex 32`. Acceso de emergencia al panel; no se reparte | Sí |
| `MEMPFZ_CLOUD_ALLOWED_PROJECTS` | `*` (los tokens gestionados se rigen solo por grants) | No |
| `MEMPFZ_CLOUD_HOST` | `0.0.0.0` | No |
| `MEMPFZ_PORT` | `18080` | No |

   La URL debe usar `mempfz_app` desde el primer arranque. `MEMPFZ_CLOUD_INSECURE_NO_AUTH` está prohibida fuera de local.
4. **Domains**: `mempfz.<dominio>` → puerto `18080`, HTTPS activado.
5. **Verificación**:
   ```bash
   curl -fsS https://mempfz.<dominio>/health
   # {"status":"ok","service":"mempfz-cloud"}
   ```

## 3. Primer administrador

Desde la **consola de la app** en Easypanel:

```bash
mempfz cloud bootstrap admin --username nelson --email <email> --issue-token mempfz-nelson-bootstrap
```

El token **se muestra una sola vez**: cópialo directamente al gestor de secretos. Crea al menos 2 administradores.

## 4. Endurecimiento

- Firewall del VPS: solo **22** (restringido por IP), **80** y **443**.
- Comprueba el rol con el que opera la app: `select current_user;` debe devolver `mempfz_app`.
- `MEMPFZ_JWT_SECRET`: rotación anual.
- `MEMPFZ_CLOUD_TOKEN_PEPPER`: rota solo ante compromiso; invalida todos los tokens y hay que reemitirlos.
- `install.sh` / `install.ps1` verifican el SHA-256 de la release antes de instalar.

## 5. Operación

- **Alta de persona**: `mempfz admin user add <usuario>` → `mempfz admin grant <usuario> <proyecto>` → enviar el bloque de invitación por un canal privado.
- **Baja**: `mempfz admin user disable <usuario>` (pierde el acceso en su siguiente petición).
- **Token comprometido**: `mempfz admin token rotate <usuario>`.
- **Actualizar versión**: anota el tag actual, haz un backup, cambia el tag de la imagen y comprueba `/health`.

## 6. Restauración de backup (ensayo trimestral)

1. Crea un entorno aislado con secretos distintos.
2. Restaura el último backup del bucket.
3. Verifica que los proyectos y memorias están completos (prueba E10).
4. Anota el resultado en `deploy/RESTORE-LOG.md`.

## 7. Capturas

Añade aquí las capturas del despliegue real:

- [ ] Proyecto `mempfz` y servicio `postgres` (sin puerto público).
- [ ] Pestaña de backups con retención de 14 días.
- [ ] Variables de entorno de `mempfz-cloud` (con valores ocultos).
- [ ] Dominio `mempfz.<dominio>` con HTTPS.
- [ ] Respuesta de `/health`.
