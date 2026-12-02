const idr = new Intl.NumberFormat("id-ID", { style: "currency", currency: "IDR", maximumFractionDigits: 0 })
export const money = (n: number | null) => (n === null ? "-" : idr.format(n))
