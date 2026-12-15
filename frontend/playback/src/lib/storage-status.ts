export interface StorageStatus {
  supported: boolean
  persisted: boolean | null
  usage?: number
  quota?: number
}

const defaultStorage = (): StorageManager | undefined =>
  typeof navigator !== "undefined" ? navigator.storage : undefined

/** Reads StorageManager info. Never throws; unsupported browsers yield {supported:false}. */
export async function readStorageStatus(storage: StorageManager | undefined = defaultStorage()): Promise<StorageStatus> {
  if (!storage) return { supported: false, persisted: null }
  const status: StorageStatus = { supported: true, persisted: null }
  try {
    if (storage.persisted) status.persisted = await storage.persisted()
  } catch {
    /* ignore */
  }
  try {
    if (storage.estimate) {
      const est = await storage.estimate()
      status.usage = est.usage
      status.quota = est.quota
    }
  } catch {
    /* ignore */
  }
  return status
}

/** Asks the browser to make storage persistent. Returns the resulting state, or null if unsupported. */
export async function requestPersistence(storage: StorageManager | undefined = defaultStorage()): Promise<boolean | null> {
  if (!storage?.persist) return null
  try {
    return await storage.persist()
  } catch {
    return false
  }
}
