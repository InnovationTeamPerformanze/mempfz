import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

const packageMetadata = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
const installerSource = readFileSync(new URL("../../../internal/setup/setup.go", import.meta.url), "utf8");
const installerPinMatches = [...installerSource.matchAll(/^\s*piMempfzPackage\s*=\s*"npm:mempfz@([^"]+)"\s*$/gm)];
const packageName = `npm:${packageMetadata.name}@${packageMetadata.version}`;
const expectedRef = `refs/tags/pi-v${packageMetadata.version}`;

if (installerPinMatches.length === 0) {
	throw new Error("Pi installer pin npm:mempfz@<version> is missing from internal/setup/setup.go");
}
if (installerPinMatches.length !== 1) {
	throw new Error("Pi installer pin npm:mempfz@<version> is ambiguous in internal/setup/setup.go");
}

const installerVersion = installerPinMatches[0][1];
if (installerVersion !== packageMetadata.version) {
	throw new Error(`Pi installer pin npm:mempfz@${installerVersion} must match package version ${packageMetadata.version}`);
}
const releaseRef = process.argv[2];
const cliPath = fileURLToPath(new URL("../cli.js", import.meta.url));

if (releaseRef !== expectedRef) {
	throw new Error(`Pi release ref ${JSON.stringify(releaseRef)} must match package version tag ${expectedRef}`);
}

const help = execFileSync(process.execPath, [cliPath], { encoding: "utf8" });
if (!help.includes(`pi install ${packageName}`)) {
	throw new Error(`Pi CLI help must include the current package ${packageName}`);
}
