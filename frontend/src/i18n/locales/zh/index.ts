import vm2api from './vm2api'
import qualityOps from './qualityOps'
import qualityAdmission from './qualityAdmission'
import accountOps from './accountOps'
import tokenGuard from './tokenGuard'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import channelMonitorV3 from './channelMonitorV3'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import sharedPool from './sharedPool'
import accountProtection from './accountProtection'
import codexTicketSettings from './codexTicketSettings'
import codexTicketCoverage from './codexTicketCoverage'
import codexModelQuality from './codexModelQuality'
import codexRequestStrategy from './codexRequestStrategy'
import proxyGroups from './proxyGroups'
import accountProxyGroups from './accountProxyGroups'

import requestTiming from './requestTiming'

export default {
  vm2api,
  qualityOps,
  qualityAdmission,
  accountOps,
  tokenGuard,
  requestTiming,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...channelMonitorV3,
  ...batchImage,
  admin,
  ...misc,
  sharedPool,
  accountProtection,
  codexTicketSettings,
  codexTicketCoverage,
  codexModelQuality,
  codexRequestStrategy,
  proxyGroups,
  accountProxyGroups,
}
