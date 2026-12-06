// Package redacttest holds a fixture for the tests that check that what
// the operator reads hides every secret.
package redacttest

// SecretName and SecretValue are the run secret Fixture holds: a test sets
// SecretName to SecretValue in the run's environment, or hides it with
// [env.SecretName].
const (
	SecretName  = "RUN_SECRET"
	SecretValue = "run-secret-value-123"
)

// Fixture is a text with the run secret and one of each shape redact.Looks
// hides, for the tests of every tool that reads files to show none of
// Values.
const Fixture = `config:
RUN_SECRET=run-secret-value-123
anthropic sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789
github ghp_abcdefghijklmnopqrstuvwxyz0123456789AB
slack xoxb-1234567890-abcdefghij
jwt eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U
-----BEGIN RSA PRIVATE KEY-----
MIIEpAIBAAKCAQEAprivatekeybody
-----END RSA PRIVATE KEY-----
db_password = "hunter2hunter2"
API_TOKEN: tokvalue-0987654321
`

// Values are the secrets Fixture holds.
var Values = []string{
	SecretValue, "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789", "ghp_abcdefghijklmnopqrstuvwxyz0123456789AB",
	"xoxb-1234567890-abcdefghij", "eyJhbGciOiJIUzI1NiJ9", "MIIEpAIBAAKCAQEAprivatekeybody", "hunter2hunter2", "tokvalue-0987654321",
}
