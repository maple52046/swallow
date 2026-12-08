/**
 * Per-provider explanation of what an Integration credential is, what it maps to, and what it
 * affects. UI copy only — it exists so the dashboard can tell a user, in plain terms, why a
 * credential is needed and what breaks without it. Kept out of the domain layer because it is
 * presentation microcopy, keyed by the integration's `providerKind`.
 */
export interface CredentialGuidance {
  /** Short, provider-specific name of the secret, e.g. "MAAS API key". */
  term: string
  /** One line: what swallow does with it. */
  purpose: string
  /** What the value actually is and where a user gets it. */
  whatItIs: string
  /** Which features it drives, and what fails when it is missing or wrong. */
  impact: string
  /** True when the provider can be used without a credential (e.g. anonymous Prometheus). */
  optional: boolean
}

/**
 * Returns credential guidance for a provider kind (`maas`, `prometheus`, `pulp`, `kubernetes`, `slurm`),
 * falling back to a generic description for an unknown kind so the UI never shows nothing.
 */
export function credentialGuidance(providerKind: string): CredentialGuidance {
  switch (providerKind) {
    case 'maas':
      return {
        term: 'MAAS API key',
        purpose: 'Required for provisioning.',
        whatItIs:
          'In MAAS, open your user menu → API keys and copy consumer:token:secret.',
        impact:
          'Without a valid key, provisioning tasks such as OS deployment and power control stop.',
        optional: false,
      }
    case 'prometheus':
      return {
        term: 'Prometheus access token',
        purpose: 'For Sites that require authenticated monitoring.',
        whatItIs: 'Use a bearer token accepted by Prometheus or Alertmanager.',
        impact: 'Metrics and alerts that require authentication.',
        optional: true,
      }
    case 'kubernetes':
      return {
        term: 'Kubernetes access token',
        purpose: 'Required to read the cluster.',
        whatItIs: 'Use a Kubernetes API token, such as a service-account token.',
        impact: 'Platform membership and live status.',
        optional: false,
      }
    case 'pulp':
      return {
        term: 'Pulp admin password',
        purpose: 'Required to sync and browse the Local Repository.',
        whatItIs: 'Use the Pulp admin password set at installation.',
        impact: 'Deployments that need this repository are blocked without a valid password.',
        optional: false,
      }
    case 'slurm':
      return {
        term: 'Slurm REST token',
        purpose: 'Required to read the cluster.',
        whatItIs: 'Use a JWT for the Slurm REST API.',
        impact: 'Live Slurm cluster status.',
        optional: false,
      }
    default:
      return {
        term: 'Access credential',
        purpose: 'Required to connect.',
        whatItIs: 'Use the credential issued by the external system.',
        impact: 'Features that use this Integration.',
        optional: false,
      }
  }
}
