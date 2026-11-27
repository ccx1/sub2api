import {describe,expect,it} from 'vitest'
import {applyAdoptedOptions,readAdoptedOptions} from '../accountAdoptedOptions'

describe('adopted video configuration updates',()=>{
  it.each([{},[],undefined])('does not rewrite inherited capabilities when video was not edited (%j)',caps=>{
    const credentials:Record<string,unknown>={openai_capabilities:caps}
    const options=readAdoptedOptions({},credentials)
    applyAdoptedOptions('qwen','apikey',options,{},credentials)
    expect(credentials.openai_capabilities).toEqual(caps)
    expect(credentials).not.toHaveProperty('qwen_video_protocol')
  })
  it.each([{},[]])('materializes inherited text and embeddings only on an explicit video change (%j)',caps=>{
    const credentials:Record<string,unknown>={openai_capabilities:caps}
    applyAdoptedOptions('qwen','apikey',{videos:true,videos_modified:true},{},credentials)
    const enabled=credentials.openai_capabilities
    if(Array.isArray(enabled)) expect(enabled).toEqual(['chat_completions','embeddings','videos'])
    else expect(enabled).toEqual({chat_completions:true,embeddings:true,videos:true})
    applyAdoptedOptions('qwen','apikey',{videos:false,videos_modified:true},{},credentials)
    const disabled=credentials.openai_capabilities
    if(Array.isArray(disabled)) expect(disabled).toEqual(['chat_completions','embeddings'])
    else expect(disabled).toEqual({chat_completions:true,embeddings:true,videos:false})
  })
  it('does not broaden explicitly denied capability objects',()=>{
    const credentials:Record<string,unknown>={openai_capabilities:{chat_completions:false,embeddings:false}}
    applyAdoptedOptions('qwen','apikey',{videos:true,videos_modified:true},{},credentials)
    expect(credentials.openai_capabilities).toEqual({chat_completions:false,embeddings:false,videos:true})
  })
})
