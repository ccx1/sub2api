import requestCapture from './requestCapture'
import groupCacheTest from './groupCacheTest'
import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import astraGateway from './astraGateway'

export default {
  ...requestCapture,
  ...groupCacheTest,
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...astraGateway,
}
