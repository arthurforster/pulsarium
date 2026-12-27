import { siFitbit, siGarmin, siHuawei, siSamsung, siXiaomi } from 'simple-icons'

export interface Brand {
  id: string
  name: string
  /** path of a logo in a 24 × 24 box */
  logo?: string
  /** the logo is a word, which needs more width */
  wide?: boolean
  /** app on the phone that shares data with Health Connect */
  app?: string
}

export const brands: Brand[] = [
  { id: 'garmin', name: 'Garmin', logo: siGarmin.path, wide: true, app: 'Garmin Connect' },
  { id: 'samsung', name: 'Samsung', logo: siSamsung.path, wide: true, app: 'Samsung Health' },
  { id: 'huawei', name: 'Huawei', logo: siHuawei.path },
  { id: 'xiaomi', name: 'Xiaomi', logo: siXiaomi.path, app: 'Mi Fitness' },
  { id: 'fitbit', name: 'Fitbit', logo: siFitbit.path, app: 'Fitbit' },
  { id: 'other', name: '' },
]
