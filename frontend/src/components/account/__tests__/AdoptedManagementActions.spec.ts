import {flushPromises,mount} from '@vue/test-utils'
import {beforeEach,describe,expect,it,vi} from 'vitest'
import BatchWhitelistSync from '../BatchWhitelistSync.vue'
import AccountPlatformSwitch from '../AccountPlatformSwitch.vue'
const mocks=vi.hoisted(()=>({sync:vi.fn(),update:vi.fn()}))
vi.mock('@/api/admin/accounts',()=>({syncUpstreamModels:mocks.sync}))
vi.mock('@/api/admin',()=>({adminAPI:{accounts:{update:mocks.update}}}))
vi.mock('vue-i18n',async original=>({...await original<typeof import('vue-i18n')>(),useI18n:()=>({t:(key:string)=>key})}))
beforeEach(()=>{vi.clearAllMocks()})
describe('adopted management actions',()=>{
  it('keeps failed model syncs separate and retries only failures',async()=>{
    mocks.sync.mockResolvedValueOnce({}).mockRejectedValueOnce(new Error('failed')).mockResolvedValueOnce({})
    const wrapper=mount(BatchWhitelistSync,{props:{accountIds:[1,2]}})
    await wrapper.get('button').trigger('click');await flushPromises()
    expect(mocks.sync.mock.calls.map(call=>call[0])).toEqual([1,2])
    expect(mocks.sync).toHaveBeenCalledWith(1,{apply:true,whitelist_only:true})
    await wrapper.findAll('button').find(button=>button.text()==='ranxiManagement.retryFailed')!.trigger('click');await flushPromises()
    expect(mocks.sync.mock.calls.map(call=>call[0])).toEqual([1,2,2]);wrapper.unmount()
  })
  it('stops pending model syncs after the active request completes',async()=>{
    let finish!:(value:unknown)=>void
    mocks.sync.mockImplementationOnce(()=>new Promise(resolve=>{finish=resolve}))
    const wrapper=mount(BatchWhitelistSync,{props:{accountIds:[1,2]}})
    await wrapper.get('button').trigger('click')
    await wrapper.findAll('button').find(button=>button.text()==='ranxiManagement.stopQueue')!.trigger('click')
    finish({});await flushPromises();expect(mocks.sync).toHaveBeenCalledTimes(1);wrapper.unmount()
  })
  it('submits only the explicit platform transition and leaves the draft owner untouched',async()=>{
    const account={id:9,platform:'openai',type:'apikey',credentials:{api_key:'synthetic'},extra:{random_proxy_enabled:true},name:'before'} as any
    mocks.update.mockResolvedValue({...account,platform:'qwen'})
    const wrapper=mount(AccountPlatformSwitch,{props:{account}})
    await wrapper.get('button').trigger('click')
    await wrapper.get('select').setValue('qwen')
    await wrapper.findAll('button').find(button=>button.text()==='ranxiManagement.platformSwitchConfirm')!.trigger('click');await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith(9,{platform:'qwen'});expect(account.platform).toBe('openai');expect(wrapper.emitted('updated')).toHaveLength(1)
    wrapper.unmount()
  })
})
