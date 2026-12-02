<template>
  <LotteryDialog :show="show" :title="t('lottery.user.prizePool')" width="extra-wide" :z-index="70"
    content-class="lottery-prize-pool-dialog" body-class="lottery-prize-pool-body" @close="$emit('close')">
    <LotteryPrizeGrid v-if="show" :prizes="prizes" />
    <template #footer>
      <button type="button" class="btn btn-secondary" data-test="lottery-prize-pool-close" @click="$emit('close')">{{ t('lottery.user.close') }}</button>
    </template>
  </LotteryDialog>
</template>

<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import LotteryDialog from './LotteryDialog.vue'
import LotteryPrizeGrid from './LotteryPrizeGrid.vue'
import type { PublicPrize } from '@/features/lottery/types'
defineProps<{ show: boolean; prizes: PublicPrize[] }>()
defineEmits<{ close: [] }>()
const { t } = useI18n()
</script>

<!-- 弹窗 Teleport 到 body，局部命名类用于限定面板和唯一滚动区。 -->
<style>
.modal-content.lottery-prize-pool-dialog{
  width:100%;min-width:0;min-height:0;
  height:min(48rem,calc(100vh - 1rem));max-height:calc(100vh - 1rem);
  height:min(48rem,calc(100dvh - 1rem));max-height:calc(100dvh - 1rem);
  overflow:hidden;
}
.lottery-prize-pool-dialog>.modal-header,.lottery-prize-pool-dialog>.modal-footer{flex-shrink:0}
.lottery-prize-pool-dialog>.lottery-prize-pool-body{
  flex:1 1 0%;min-width:0;min-height:0;overflow-x:hidden;overflow-y:auto;
  overscroll-behavior-y:contain;scrollbar-gutter:stable;
}
@media(min-width:640px){
  .modal-content.lottery-prize-pool-dialog{
    height:min(48rem,calc(100vh - 2rem));max-height:calc(100vh - 2rem);
    height:min(48rem,calc(100dvh - 2rem));max-height:calc(100dvh - 2rem);
  }
}
</style>
