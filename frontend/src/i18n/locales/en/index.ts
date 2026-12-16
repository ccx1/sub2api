import digitalLife from './digitalLife'
import dashboardUI from './dashboardUI'
import vm2api from './vm2api'
import lottery from './lottery'
import billing from './billing'
import invoice from './invoice'
import loadBalancer from './loadBalancer'
import videoTasks from './videoTasks'
import { defaultCreditDisplayMessages } from '@/utils/creditDisplay'
import usageApi from './usageApi'
import ranxiManagement from './ranxiManagement'
import moderationAccounts from './moderationAccounts'
import accountRuntime from './accountRuntime'
import ipAudit from './ipAudit'
import apiKeyModelPolicy from './apiKeyModelPolicy'
import apiKeyAccountPolicy from './apiKeyAccountPolicy'
import batchUpstreamWhitelist from './batchUpstreamWhitelist'
import pelicanQuestionBank from './pelicanQuestionBank'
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
import oauthAddressPolicy from './oauthAddressPolicy'
import proxyGroups from './proxyGroups'
import accountProxyGroups from './accountProxyGroups'
import mediaGeneration from './mediaGeneration'
import oauthOps from './oauthOps'
import errorInsights from './errorInsights'
import modelTrace from './modelTrace'

import requestTiming from './requestTiming'

import coupon from './coupon'
import uidPayment from './uidPayment'

export default {
  dashboardUI,
  digitalLife,
  uidPayment,
  coupon,
  creditDisplay: defaultCreditDisplayMessages('en'),
  lottery,
  billing,
  invoice,
  loadBalancer,
  videoTasks,
  usageApi,
  ranxiManagement,
  moderationAccounts,
  accountRuntime,
  ipAudit,
  apiKeyModelPolicy,
  apiKeyAccountPolicy,
  batchUpstreamWhitelist,
  pelicanQuestionBank,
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
  oauthAddressPolicy,
  proxyGroups,
  accountProxyGroups,
  mediaGeneration,
  oauthOps,
  errorInsights,
  modelTrace,
}
import twoFAAdmission from './twoFAAdmission'
