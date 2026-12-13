import { describe, expect, test } from "bun:test";
import {
  agentSetupManagementUrl,
  agentSetupReleaseVersion,
  cliSnippet,
  dockerComposeSnippet,
  dockerImageForRepository,
  isValidScriptRef,
  isValidRepository,
  linuxInstallSnippet,
  linuxRepairTrustSnippet,
  envQuote,
  linuxManagedUpdaterBootstrapSnippet,
  linuxUninstallSnippet,
  normalizeReleaseVersion,
  normalizeRepository,
  normalizeScriptRef,
  scriptRefForVersion,
  shellQuote,
  yamlQuote,
} from "@/lib/agentSetupSnippets";

const baseInput = {
  managementUrl: "https://mgmt.example.test/",
  agentId: "agent-mfrggzdfmztwq2lkmmxgg33nna",
  agentToken: "token_value",
  repository: "ExampleUser/p2pstream",
  version: "v1.2.3",
};

describe("agentSetupSnippets", () => {
  test("bootstrap uses the selected environment when it has no advertised management URL", () => {
    expect(agentSetupManagementUrl("", "https://remote.example.test:8081/", "http://127.0.0.1:5173"))
      .toBe("https://remote.example.test:8081");
  });

  test("bootstrap prefers the server's advertised host-reachable URL", () => {
    expect(agentSetupManagementUrl(" https://agents.example.test/ ", "https://remote.internal:8081", "https://parent.example.test"))
      .toBe("https://agents.example.test");
  });

  test("local bootstrap retains development and deployed management origins", () => {
    expect(agentSetupManagementUrl(undefined, undefined, "http://127.0.0.1:5173")).toBe("https://127.0.0.1:8081");
    expect(agentSetupManagementUrl("", undefined, "https://management.example.test")).toBe("https://management.example.test");
  });

  test("remote setup replaces advertised loopback and wildcard addresses with the saved environment", () => {
    for (const configured of ["https://localhost:8081", "https://localhost.:8081", "https://127.0.0.1:8081", "https://127.1:8081", "https://[::1]:8081", "https://0.0.0.0:8081", "https://[::]:8081"]) {
      expect(agentSetupManagementUrl(configured, "https://remote.example.test:8443/", "http://127.0.0.1:5173")).toBe("https://remote.example.test:8443");
    }
  });

  test("setup release defaults to the selected server before the UI build", () => {
    expect(agentSetupReleaseVersion("v1.2.3-staging.84", "v1.2.3-staging.83")).toBe("v1.2.3-staging.84");
    expect(agentSetupReleaseVersion("dev", "v1.2.3")).toBe("v1.2.3");
    expect(agentSetupReleaseVersion("dev", "dev")).toBe("latest");
  });

  test("quotes shell values safely", () => {
    expect(shellQuote("plain")).toBe("'plain'");
    expect(shellQuote("token'value")).toBe("'token'\\''value'");
    for (const quote of [shellQuote, yamlQuote, envQuote]) {
      for (const control of ["\n", "\r", "\x03", "\x1b", "\x7f", "\u202e", "\u2067", "\u2028"]) {
        expect(() => quote("a" + control + "b")).toThrow();
      }
    }
    expect(shellQuote("")).toBe("''");
  });

  test("quotes YAML values safely", () => {
    expect(yamlQuote("token:value")).toBe("\"token:value\"");
    expect(() => cliSnippet({ ...baseInput, agentId: "invalid id" })).toThrow();
    expect(() => linuxInstallSnippet({ ...baseInput, agentToken: "bad;token" })).toThrow();
  });

  test("repairs trust with a verified release installer", () => {
    const command = linuxRepairTrustSnippet("Y2VydA==");
    expect(command).toContain("P2PSTREAM_REPAIR_TRUST=true");
    expect(command).toContain("fetch_verified");
    expect(command).not.toContain("bash ''");
    expect(command).not.toContain("P2PSTREAM_AGENT_BINARY_FILE");
  });

  test("normalizes repository values", () => {
    expect(normalizeRepository("https://github.com/Owner/p2pstream.git")).toBe("Owner/p2pstream");
    expect(normalizeRepository("git@github.com:Owner/p2pstream.git")).toBe("Owner/p2pstream");
    expect(normalizeRepository("")).toBe("Kirari04/p2pstream");
  });

  test("rejects unsafe repository values before building snippets", () => {
    for (const repository of [
      "owner/repo;id",
      "owner/repo$(id)",
      "owner/repo\nid",
      "owner /repo",
      "https://evil.example/owner/repo",
    ]) {
      expect(isValidRepository(repository)).toBe(false);
      expect(() => normalizeRepository(repository)).toThrow("GitHub repository must use owner/repo");
      expect(() => linuxInstallSnippet({ ...baseInput, repository })).toThrow("GitHub repository must use owner/repo");
    }
  });

  test("uses GHCR image default from repository", () => {
    expect(dockerImageForRepository("ExampleUser/p2pstream")).toBe("ghcr.io/exampleuser/p2pstream:latest");
    expect(dockerImageForRepository("ExampleUser/p2pstream", "v1.2.3-staging.17")).toBe("ghcr.io/exampleuser/p2pstream:v1.2.3-staging.17");
    expect(dockerImageForRepository("ExampleUser/p2pstream", "v1.2.3")).toBe("ghcr.io/exampleuser/p2pstream:v1.2.3");
  });

  test("builds one-line Linux installer snippet", () => {
    const snippet = linuxInstallSnippet(baseInput);

    expect(snippet).toStartWith("sudo env ");
    expect(snippet).toContain("MANAGEMENT_URL='https://mgmt.example.test'");
    expect(snippet).toContain("AGENT_ID='agent-mfrggzdfmztwq2lkmmxgg33nna'");
    expect(snippet).toContain(`AGENT_TOKEN=${shellQuote(baseInput.agentToken)}`);
    expect(snippet).not.toContain("read -r");
    expect(snippet).not.toContain("AGENT_ALLOW_TARGETS");
    expect(snippet).toContain("P2PSTREAM_REPOSITORY='ExampleUser/p2pstream'");
    expect(snippet).toContain("P2PSTREAM_VERSION='v1.2.3'");
    expect(snippet).not.toContain("/path/to");
    expect(snippet).toContain("sha256sum --check");
    expect(snippet).toContain("curl --proto");
    expect(snippet).not.toContain("\n");
  });

  test("bootstraps the managed updater only with its separate one-time enrollment token", () => {
    const snippet = linuxInstallSnippet({
      ...baseInput,
      enableManagedUpdates: true,
      updaterEnrollmentToken: "p2puet_separate-root-owned-bootstrap",
      agentUpdateAuthorityPublicKeyBase64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      agentUpdateAuthorityKeyId: "a".repeat(64),
      agentUpdateAuthorityEpoch: 1n,
    });

    expect(snippet).toContain("P2PSTREAM_ENABLE_MANAGED_UPDATES=true");
    expect(snippet).toContain("P2PSTREAM_UPDATER_ENROLLMENT_TOKEN='p2puet_separate-root-owned-bootstrap'");
    expect(snippet).toContain("P2PSTREAM_AGENT_UPDATE_AUTHORITY_PUBLIC_KEY_BASE64='AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='");
    expect(snippet).toContain(`P2PSTREAM_AGENT_UPDATE_AUTHORITY_KEY_ID='${"a".repeat(64)}'`);
    expect(snippet).toContain("P2PSTREAM_AGENT_UPDATE_AUTHORITY_EPOCH='1'");
    expect(snippet).toContain("P2PSTREAM_AGENT_UPDATE_CHANNEL='stable'");
    expect(snippet).not.toContain("read -r");
    expect(dockerComposeSnippet({ ...baseInput, enableManagedUpdates: true, updaterEnrollmentToken: "p2puet_unused" }))
      .not.toContain("P2PSTREAM_UPDATER_ENROLLMENT_TOKEN");
    expect(cliSnippet({ ...baseInput, enableManagedUpdates: true, updaterEnrollmentToken: "p2puet_unused" }))
      .not.toContain("P2PSTREAM_UPDATER_ENROLLMENT_TOKEN");
  });

  test("fails closed when managed-update authorization is incomplete", () => {
    expect(() => linuxInstallSnippet({ ...baseInput, enableManagedUpdates: true })).toThrow("pinned management authority");
    expect(() => linuxInstallSnippet({
      ...baseInput,
      enableManagedUpdates: true,
      updaterEnrollmentToken: "p2puet_token",
    })).toThrow("pinned management authority");
  });

  test("builds updater-only bootstrap without exposing or rotating the tunnel token", () => {
    const snippet = linuxManagedUpdaterBootstrapSnippet({
      managementUrl: "https://mgmt.example.test:8081/",
      agentId: "agent-existing",
      updaterEnrollmentToken: "p2puet_one-time",
      agentUpdateAuthorityPublicKeyBase64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      agentUpdateAuthorityKeyId: "a".repeat(64),
      agentUpdateAuthorityEpoch: 9n,
	  currentTunnelVersion: "v1.0.0",
	  currentTunnelCommit: "b".repeat(40),
      repository: "ExampleUser/p2pstream",
      version: "v1.2.3",
    });
    expect(snippet).toContain("MANAGEMENT_URL='https://mgmt.example.test:8081'");
    expect(snippet).toContain("AGENT_ID='agent-existing'");
    expect(snippet).toContain("P2PSTREAM_ENABLE_MANAGED_UPDATES=true");
    expect(snippet).toContain("P2PSTREAM_UPDATER_ENROLLMENT_TOKEN='p2puet_one-time'");
    expect(snippet).not.toContain("read -r");
    expect(snippet).toContain("P2PSTREAM_AGENT_UPDATE_AUTHORITY_EPOCH='9'");
	expect(snippet).toContain("P2PSTREAM_EXISTING_TUNNEL_VERSION='v1.0.0'");
	expect(snippet).toContain(`P2PSTREAM_EXISTING_TUNNEL_COMMIT='${"b".repeat(40)}'`);
    expect(snippet).not.toContain("AGENT_TOKEN=");
    expect(snippet).not.toContain("\n");
  });

  test("rejects a noncanonical live tunnel version during updater bootstrap", () => {
    expect(() => linuxManagedUpdaterBootstrapSnippet({
      managementUrl: "https://mgmt.example.test:8081/",
      agentId: "agent-existing",
      updaterEnrollmentToken: "p2puet_one-time",
      agentUpdateAuthorityPublicKeyBase64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      agentUpdateAuthorityKeyId: "a".repeat(64),
      agentUpdateAuthorityEpoch: 9n,
      currentTunnelVersion: "v1.2.3-staging.01",
      currentTunnelCommit: "b".repeat(40),
      repository: "ExampleUser/p2pstream",
      version: "v1.2.3-staging.17",
    })).toThrow("exact live tunnel version and commit");
  });

  test("repairs an enrolled updater without a live build report or tunnel token", () => {
    const snippet = linuxManagedUpdaterBootstrapSnippet({
      managementUrl: "https://mgmt.example.test:8081/",
      agentId: "agent-existing",
      updaterEnrollmentToken: "p2puet_one-time",
      agentUpdateAuthorityPublicKeyBase64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      agentUpdateAuthorityKeyId: "a".repeat(64),
      agentUpdateAuthorityEpoch: 9n,
      currentTunnelVersion: "",
      currentTunnelCommit: "",
      repository: "ExampleUser/p2pstream",
      version: "v1.2.3",
    }, true);
    expect(snippet).toContain("P2PSTREAM_UPDATER_ENROLLMENT_TOKEN='p2puet_one-time'");
    expect(snippet).not.toContain("P2PSTREAM_EXISTING_TUNNEL_");
    expect(snippet).not.toContain("AGENT_TOKEN=");
    expect(snippet).not.toContain("EnvironmentFile=");
  });

  test("uses immutable staging prereleases in Linux installer snippets", () => {
    const version = "v1.2.3-staging.17";
    const snippet = linuxInstallSnippet({ ...baseInput, version });
    expect(snippet).toContain(`P2PSTREAM_VERSION='${version}'`);
    expect(dockerComposeSnippet({ ...baseInput, version })).toContain(`image: \"ghcr.io/exampleuser/p2pstream:${version}\"`);
    expect(() => linuxInstallSnippet({ ...baseInput, version: "staging" })).toThrow("latest or an exact SemVer tag");
    const managedSnippet = linuxInstallSnippet({
      ...baseInput,
      version,
      enableManagedUpdates: true,
      updaterEnrollmentToken: "p2puet_staging",
      agentUpdateAuthorityPublicKeyBase64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
      agentUpdateAuthorityKeyId: "a".repeat(64),
      agentUpdateAuthorityEpoch: 1n,
    });
    expect(managedSnippet).toContain("P2PSTREAM_AGENT_UPDATE_CHANNEL='staging'");
  });

  test("adds pinned release version to Linux installer and Docker snippets", () => {
    const snippet = linuxInstallSnippet({ ...baseInput, version: "v1.2.3" });

    expect(snippet).not.toContain("raw.githubusercontent.com");
    expect(snippet).toContain("P2PSTREAM_VERSION='v1.2.3'");
    expect(dockerComposeSnippet({ ...baseInput, version: "v1.2.3" })).toContain("image: \"ghcr.io/exampleuser/p2pstream:v1.2.3\"");
    expect(cliSnippet({ ...baseInput, version: "v1.2.3" })).not.toContain("P2PSTREAM_VERSION");
  });

  test("validates release versions and installer script refs", () => {
    expect(normalizeReleaseVersion("")).toBe("latest");
    expect(normalizeReleaseVersion("v1.2.3-staging.17")).toBe("v1.2.3-staging.17");
    expect(scriptRefForVersion("latest")).toBe("main");
    expect(scriptRefForVersion("v1.2.3-staging.17")).toBe("v1.2.3-staging.17");
    expect(scriptRefForVersion("v1.2.3")).toBe("v1.2.3");
    expect(normalizeScriptRef("", "latest")).toBe("main");
    expect(normalizeScriptRef("abcdef0", "latest")).toBe("abcdef0");
    expect(isValidScriptRef("staging")).toBe(false);

    for (const version of ["staging", "nightly", "dev", "v1.2", "v1.2.3-01", "latest;id"]) {
      expect(() => normalizeReleaseVersion(version)).toThrow("Release version must be latest or an exact SemVer tag.");
      expect(() => linuxInstallSnippet({ ...baseInput, version })).toThrow();
      expect(() => dockerComposeSnippet({ ...baseInput, version })).toThrow("Release version must be latest or an exact SemVer tag.");
    }

    for (const scriptRef of ["main;id", "feature/test", "../main", "main\nid", ""]) {
      if (scriptRef === "") continue;
      expect(isValidScriptRef(scriptRef)).toBe(false);
      expect(() => normalizeScriptRef(scriptRef, "latest")).toThrow("Installer script ref must be main, an exact SemVer tag, or a commit SHA.");
    }
  });

  test("downloads the versioned Linux uninstaller automatically", () => {
    const snippet = linuxUninstallSnippet({});

    expect(snippet).toStartWith("sudo env P2PSTREAM_UNINSTALL_CONFIRM=full-purge bash -c ");
    expect(snippet).toContain("uninstall-agent.sh");
    expect(snippet).not.toContain("/path/to");
    expect(snippet).not.toContain("\n");
  });

  test("builds Linux uninstall snippet with an explicit local path and no agent secrets", () => {
    const snippet = linuxUninstallSnippet({ installerPath: "/srv/pinned/uninstall-agent-v1.2.3.sh" });

    expect(snippet).toContain("sudo env P2PSTREAM_UNINSTALL_CONFIRM=full-purge bash '/srv/pinned/uninstall-agent-v1.2.3.sh'");
    expect(snippet).not.toContain("AGENT_TOKEN");
    expect(snippet).not.toContain("AGENT_ID");
    expect(snippet).not.toContain("MANAGEMENT_URL");
  });

  test("rejects unsafe local installer and binary paths", () => {
    expect(() => linuxInstallSnippet({ ...baseInput, installerPath: "https://example.test/install.sh" })).toThrow("clean absolute local path");
    expect(() => linuxInstallSnippet({ ...baseInput, agentBinaryPath: "/tmp/../evil" })).toThrow("clean absolute local path");
    expect(() => linuxUninstallSnippet({ installerPath: "/tmp//evil" })).toThrow("clean absolute local path");
  });

  test("adds TLS variables only when enabled", () => {
    const withoutTLS = linuxInstallSnippet(baseInput);
    const withTLS = linuxInstallSnippet({
      ...baseInput,
      tls: {
        enabled: true,
        managementCAFile: "/etc/p2pstream/ca.pem",
        agentTLSCertFile: "/etc/p2pstream/agent.crt.pem",
        agentTLSKeyFile: "/etc/p2pstream/agent.key.pem",
      },
    });

    expect(withoutTLS).not.toContain("MANAGEMENT_CA_FILE");
    expect(withTLS).toContain("MANAGEMENT_CA_FILE='/etc/p2pstream/ca.pem'");
    expect(withTLS).toContain("AGENT_TLS_CERT_FILE='/etc/p2pstream/agent.crt.pem'");
    expect(withTLS).toContain("AGENT_TLS_KEY_FILE='/etc/p2pstream/agent.key.pem'");
  });

  test("embeds management CA base64 in setup snippets", () => {
    const input = {
      ...baseInput,
      tls: {
        enabled: true,
        managementCAPEMBase64: "LS0tQ0EtLS0=",
      },
    };

    expect(linuxInstallSnippet(input)).toContain("MANAGEMENT_CA_PEM_BASE64='LS0tQ0EtLS0='");
    expect(dockerComposeSnippet(input)).toContain("MANAGEMENT_CA_PEM_BASE64: \"LS0tQ0EtLS0=\"");
    expect(dockerComposeSnippet(input)).toContain('MANAGEMENT_TRUST_FILE: "/data/management-ca.pem"');
    expect(dockerComposeSnippet(input)).toContain("p2pstream-agent-state:/data");
    expect(cliSnippet(input)).toContain("MANAGEMENT_CA_PEM_BASE64='LS0tQ0EtLS0='");
  });

  test("adds explicit insecure management opt-in for HTTP snippets", () => {
    const input = {
      ...baseInput,
      managementUrl: "http://mgmt.example.test",
      tls: {
        allowInsecureManagement: true,
      },
    };

    expect(linuxInstallSnippet(input)).toContain("AGENT_ALLOW_INSECURE_MANAGEMENT=true");
    expect(dockerComposeSnippet(input)).toContain("AGENT_ALLOW_INSECURE_MANAGEMENT: \"true\"");
    expect(cliSnippet(input)).toContain("AGENT_ALLOW_INSECURE_MANAGEMENT=true");
  });

  test("builds Docker Compose snippet with selected pinned image", () => {
    const snippet = dockerComposeSnippet(baseInput);

    expect(snippet).toContain("image: \"ghcr.io/exampleuser/p2pstream:v1.2.3\"");
    expect(snippet).toContain("command: [\"/app/p2pstream\", \"agent\"]");
    expect(snippet).toContain("MANAGEMENT_URL: \"https://mgmt.example.test\"");
    expect(snippet).toContain("AGENT_TOKEN: \"token_value\"");
    expect(snippet).toContain("p2pstream-agent-state:");
    expect(snippet).not.toContain("AGENT_ALLOW_TARGETS");
  });

  test("builds CLI snippet without repository fields", () => {
    const snippet = cliSnippet(baseInput);

    expect(snippet).toBe("MANAGEMENT_URL='https://mgmt.example.test' AGENT_PIN_MANAGEMENT_CA=true MANAGEMENT_TRUST_FILE='./p2pstream-agent-state/management-ca.pem' AGENT_ID='agent-mfrggzdfmztwq2lkmmxgg33nna' AGENT_TOKEN='token_value' p2pstream agent");
  });

  test("uses an explicit custom agent destination allowlist", () => {
    const input = { ...baseInput, allowTargets: ["app.internal:443", "10.0.5.0/24:8080"] };
    expect(linuxInstallSnippet(input)).toContain("AGENT_ALLOW_TARGETS='app.internal:443,10.0.5.0/24:8080'");
    expect(dockerComposeSnippet(input)).toContain("AGENT_ALLOW_TARGETS: \"app.internal:443,10.0.5.0/24:8080\"");
  });

  test("uses an explicit unrestricted destination opt-in", () => {
    const input = { ...baseInput, allowAnyTarget: true };
    expect(linuxInstallSnippet(input)).toContain("AGENT_ALLOW_ANY_TARGET=true");
    expect(dockerComposeSnippet(input)).toContain('AGENT_ALLOW_ANY_TARGET: "true"');
    expect(() => cliSnippet({ ...input, allowTargets: ["app.internal:443"] })).toThrow("cannot be combined");
  });
});
