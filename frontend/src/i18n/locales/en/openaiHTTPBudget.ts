export default {
  title: 'HTTP upload timeout', inherit: 'Inherit defaults', disabled: 'Disable upload timeout', custom: 'Custom upload timeout', seconds: 'Seconds (1–1800)',
  hint: 'Applies to local OpenAI HTTP egress. Normal long streams continue after upload. Zero disables the limit; clearing an override follows defaults or the global setting.',
  invalid: 'OpenAI upload timeout must be an integer from 0 to 1800'
}
