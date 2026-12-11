export type OperationMode = 'send' | 'receive' | 'retire'

export interface OperationTabConfig {
  labelKey: 'operations.tabSend' | 'operations.tabReceive' | 'operations.tabRetire'
  descriptionKey: 'operations.tabSendDesc' | 'operations.tabReceiveDesc' | 'operations.tabRetireDesc'
  icon: string
  color: 'yellow' | 'green' | 'red'
}

export const OPERATION_TAB_CONFIG: Record<OperationMode, OperationTabConfig> = {
  send: {
    labelKey: 'operations.tabSend',
    descriptionKey: 'operations.tabSendDesc',
    icon: '🔄',
    color: 'yellow',
  },
  receive: {
    labelKey: 'operations.tabReceive',
    descriptionKey: 'operations.tabReceiveDesc',
    icon: '✅',
    color: 'green',
  },
  retire: {
    labelKey: 'operations.tabRetire',
    descriptionKey: 'operations.tabRetireDesc',
    icon: '🗑️',
    color: 'red',
  },
}

export interface TransactionTypeMeta {
  labelKey:
    | 'operationTypes.registration'
    | 'operationTypes.sendToRefill'
    | 'operationTypes.receiveFromRefill'
    | 'operationTypes.retirement'
  icon: string
}

export const TRANSACTION_TYPE_META: Record<string, TransactionTypeMeta> = {
  OPERATION_TYPE_REGISTRATION: {
    labelKey: 'operationTypes.registration',
    icon: '📝',
  },
  OPERATION_TYPE_SEND_TO_REFILL: {
    labelKey: 'operationTypes.sendToRefill',
    icon: '🔄',
  },
  OPERATION_TYPE_RECEIVE_FROM_REFILL: {
    labelKey: 'operationTypes.receiveFromRefill',
    icon: '✅',
  },
  OPERATION_TYPE_RETIREMENT: {
    labelKey: 'operationTypes.retirement',
    icon: '🗑️',
  },
}
