export default {
  title: 'Ticket coverage',
  refresh: 'Refresh coverage',
  hint: 'Usable tickets on this instance are sampled every 5 seconds without model requests. Gaps longer than 15 seconds are excluded. Restarting or changing participation or policy resets the observation; this is not historical coverage or a service SLA.',
  overall: '{count} participating accounts · average ticket coverage {percent}',
  account: 'Account',
  ready: 'With tickets',
  missing: 'Without tickets',
  ratio: 'Coverage',
  empty: 'No participating accounts or valid samples yet. Refresh later.',
  failed: 'Unable to load ticket coverage. Retry manually.',
}
