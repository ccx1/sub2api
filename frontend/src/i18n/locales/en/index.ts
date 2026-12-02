import vm2api from './vm2api'
import lottery from './lottery'
import { defaultCreditDisplayMessages } from '@/utils/creditDisplay'
import usageApi from './usageApi'
import ranxiManagement from './ranxiManagement'
import moderationAccounts from './moderationAccounts'
import accountRuntime from './accountRuntime'
import ipAudit from './ipAudit'
import apiKeyModelPolicy from './apiKeyModelPolicy'
import qualityOps from './qualityOps'
import qualityAdmission from './qualityAdmission'
import accountOps from './accountOps'
import tokenGuard from './tokenGuard'
import tokenGuardV2 from './tokenGuardV2'
import siwc from './siwc'
import openaiHTTPBudget from './openaiHTTPBudget'
import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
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
  creditDisplay: defaultCreditDisplayMessages('en'),
  lottery,
  usageApi,
  ranxiManagement,
  moderationAccounts,
  accountRuntime,
  ipAudit,
  apiKeyModelPolicy,
  twoFAAdmission,
  vm2api,
  qualityOps,
  qualityAdmission,
  accountOps,
  tokenGuard,
  tokenGuardV2,
  siwc,
  openaiHTTPBudget,
  requestTiming,
  adminAccessKeys,
  mcp,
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
import twoFAAdmission from './twoFAAdmission'
