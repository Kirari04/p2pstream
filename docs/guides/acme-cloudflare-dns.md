# Issue a Wildcard Certificate with Cloudflare DNS-01

Issue an ACME certificate through Cloudflare DNS-01 for wildcard hosts or deployments where validation ports cannot be exposed.

## Use This When

Use DNS-01 when you need `*.example.com`, or when HTTP-01 and TLS-ALPN-01 cannot reach p2pstream from the public internet.

## Prerequisites

- The domain is hosted in Cloudflare DNS.
- A Cloudflare API token that can edit DNS records for the target zone.
- The Cloudflare zone ID.
- Outbound HTTPS access to the Cloudflare and ACME APIs, plus outbound UDP and TCP port 53 access to the zone's authoritative nameservers. No inbound listener port is required for DNS-01 validation.

  :::tip Finding your Zone ID
  In the Cloudflare dashboard, select your domain. The Zone ID appears in the right-hand sidebar under **API**.
  :::

- An HTTPS listener such as `public-https`.

## Steps

1. In Cloudflare, create a scoped API token with DNS edit permission for the target zone.
2. Open **TLS**, go to the **DNS Credentials** section, and select **Add DNS credential**:

   | Field | Value |
   | --- | --- |
   | Name | `cloudflare-example` |
   | Provider | Cloudflare |
   | Zone ID | your Cloudflare zone ID |
   | API token | your scoped token |
   | Enabled | On |

   The API token is stored server-side and later shown as set, not echoed back in full.

   <figure class="doc-screenshot">
     <img src="../assets/new/tls_dns_credential_modal.png" alt="p2pstream Edit DNS Credential drawer showing the Cloudflare zone ID and saved API token state">
     <figcaption>The DNS credential drawer stores the Cloudflare zone ID and API token server-side so DNS-01 certificate mappings can create ACME validation records.</figcaption>
   </figure>

3. On **TLS**, select **Add certificate** and create the certificate mapping:

   | Field | Value |
   | --- | --- |
   | Listener | `public-https` |
   | Hostname pattern | `*.example.com` |
   | Method | `DNS-01` |
   | CA | Let's Encrypt staging first |
   | Email | your ACME account email |
   | DNS credential | `cloudflare-example` |
   | Enabled | On |

   <figure class="doc-screenshot">
     <img src="../assets/new/tls_dnschallenge_cloudflare_modal.png" alt="p2pstream Edit TLS Mapping drawer showing DNS-01 with a wildcard hostname and Cloudflare credential">
     <figcaption>The DNS-01 mapping drawer selects the wildcard hostname pattern, HTTPS listener, ACME CA, and Cloudflare credential used for validation.</figcaption>
   </figure>

4. After staging issuance works, switch the CA to Let's Encrypt production and renew.

5. Under **Proxy → Sites**, assign the hostnames to sites on `public-https`, add routes, and publish the sites. The wildcard certificate supplies TLS coverage. Each site still needs its own routing configuration.

   | Site hostname | Route path prefix | Target |
   | --- | --- | --- |
   | `app.example.com` | `/` | `app` |
   | `media.example.com` | `/` | `media` |
   | `*.example.com` | `/` | `fallback` |

## Verification

The certificate status should become ready. Then test a routed wildcard host:

```bash
curl -I https://app.example.com
```

## Troubleshooting

| Symptom | Check |
| --- | --- |
| DNS credential rejected | Zone ID cannot be empty or contain whitespace/path characters. |
| Certificate issuance fails | Token must edit DNS records for the zone. |
| Public delegation mismatch | The configured Zone ID must identify the active Cloudflare zone whose assigned nameservers match the domain's public NS records. |
| Authoritative TXT check times out | Permit outbound UDP and TCP port 53 from the p2pstream container to the authoritative nameservers. The error identifies the nameserver that did not return the expected record. |
| TLS works but route fails | Open the hostname's site under **Proxy → Sites**, check publication and listener assignments, and add or fix its route. |
| Apex host not covered | `*.example.com` does not cover `example.com`; add a separate mapping if needed. |

## Next Steps

- [ACME HTTP/TLS-ALPN](./acme-http-tls-alpn)
- [Public TLS and ACME reference](../reference/public-tls-acme)
- [Routing rules reference](../reference/routing-rules)
