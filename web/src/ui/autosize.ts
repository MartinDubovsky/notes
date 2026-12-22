/** Grows a textarea with its text where the browser cannot do it with field-sizing. */
export const autosize = (_value: string) => (el: HTMLTextAreaElement) => {
  if (CSS.supports('field-sizing', 'content')) return
  const fit = () => {
    el.style.height = 'auto'
    el.style.height = `${el.scrollHeight}px`
  }
  fit()
  addEventListener('resize', fit)
  return () => removeEventListener('resize', fit)
}
