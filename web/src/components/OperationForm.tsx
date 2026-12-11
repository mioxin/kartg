import React, { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

interface OperationFormProps {
  cartridgeId: string
  operationType: 'send' | 'receive' | 'retire'
  onSubmit: (cartridgeId: string, comment: string) => Promise<void>
  onCancel: () => void
  disabled: boolean
}

interface FormData {
  comment: string
}

const operationConfig = {
  send: {
    submitKey: 'operationForm.sendSubmit' as const,
    submitColor: 'bg-yellow-600 hover:bg-yellow-700',
    commentRequired: false,
  },
  receive: {
    submitKey: 'operationForm.receiveSubmit' as const,
    submitColor: 'bg-green-600 hover:bg-green-700',
    commentRequired: false,
  },
  retire: {
    submitKey: 'operationForm.retireSubmit' as const,
    submitColor: 'bg-red-600 hover:bg-red-700',
    commentRequired: true, // Для утилизации комментарий обязателен
  },
}

export const OperationForm: React.FC<OperationFormProps> = ({
  cartridgeId,
  operationType,
  onSubmit,
  onCancel,
  disabled,
}) => {
  const { t, i18n } = useTranslation()
  const config = operationConfig[operationType]
  const { register, handleSubmit, formState: { errors, isSubmitting }, trigger } = useForm<FormData>({
    defaultValues: {
      comment: '',
    },
  })

  useEffect(() => {
    if (Object.keys(errors).length > 0) {
      void trigger()
    }
  }, [i18n.resolvedLanguage, errors, trigger])

  const handleFormSubmit = async (data: FormData) => {
    if (disabled) return
    await onSubmit(cartridgeId, data.comment)
  }

  return (
    <form onSubmit={handleSubmit(handleFormSubmit)}>
      <div className="space-y-4">
        <div>
          <label className="block text-sm font-medium text-gray-700 mb-1">
            {t('operationForm.cartridgeIdLabel')}
          </label>
          <input
            type="text"
            value={cartridgeId}
            disabled
            className="w-full px-3 py-2 border border-gray-300 rounded-md bg-gray-50 text-gray-500"
          />
        </div>

        <div>
          <label className="block text-sm font-medium text-gray-700 mb-1">
            {t('operationForm.commentLabel')} {config.commentRequired && <span className="text-red-500">*</span>}
          </label>
          <textarea
            {...register('comment', {
              required: config.commentRequired ? t('operationForm.commentRequired') : false,
              minLength: config.commentRequired ? {
                value: 10,
                message: t('operationForm.commentMinLength'),
              } : undefined,
            })}
            rows={3}
            className="w-full px-3 py-2 border border-gray-300 rounded-md shadow-sm focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-blue-500"
            placeholder={
              config.commentRequired
                ? t('operationForm.commentPlaceholderRetire')
                : t('operationForm.commentPlaceholderOptional')
            }
          />
          {errors.comment && <p className="mt-1 text-sm text-red-600">{errors.comment.message}</p>}
        </div>

        <div className="flex justify-end space-x-3 pt-4">
          <button
            type="button"
            onClick={onCancel}
            className="px-4 py-2 text-sm font-medium text-gray-700 bg-white border border-gray-300 rounded-md hover:bg-gray-50"
          >
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            disabled={disabled || isSubmitting}
            className={`px-4 py-2 text-sm font-medium text-white border border-transparent rounded-md disabled:opacity-50 ${config.submitColor}`}
          >
            {isSubmitting ? t('operationForm.submitting') : t(config.submitKey)}
          </button>
        </div>
      </div>
    </form>
  )
}
