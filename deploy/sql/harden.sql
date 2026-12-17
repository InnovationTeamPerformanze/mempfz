-- MemPFZ: endurecimiento de Postgres. Ejecutar UNA vez, antes del primer arranque de la app.
-- Conexión: usuario administrador (pgadmin) sobre la base mempfz_cloud, p. ej.:
--   psql "postgres://pgadmin:<contraseña-admin>@<host-interno>:5432/mempfz_cloud" -f deploy/sql/harden.sql
-- Antes de ejecutar, sustituye '<contraseña ≥32>' por una contraseña aleatoria (por ejemplo `openssl rand -hex 32`)
-- y guárdala en el gestor de secretos: la necesitarás en MEMPFZ_DATABASE_URL.

-- ATENCIÓN: no ejecutes el archivo con el marcador sin sustituir (el rol quedaría con una contraseña pública). No es idempotente: falla si el rol ya existe.
create role mempfz_app login password '<contraseña ≥32>' nosuperuser nocreatedb nocreaterole;
alter database mempfz_cloud owner to mempfz_app;
\c mempfz_cloud
alter schema public owner to mempfz_app;
revoke create on schema public from public;

-- Verificación posterior (conectado como mempfz_app):  select current_user;  -- debe devolver mempfz_app
