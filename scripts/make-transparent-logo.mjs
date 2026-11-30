import { readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { deflateSync, inflateSync } from 'node:zlib'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const inputPath = path.join(root, 'frontend', 'public', 'logo.png')
const outputPath = path.join(root, 'frontend', 'public', 'logo-transparent.png')
const signature = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10])

function paeth(a, b, c) {
  const p = a + b - c
  const pa = Math.abs(p - a)
  const pb = Math.abs(p - b)
  const pc = Math.abs(p - c)
  if (pa <= pb && pa <= pc) return a
  if (pb <= pc) return b
  return c
}

function crc32(buffer) {
  let crc = 0xffffffff
  for (const byte of buffer) {
    crc ^= byte
    for (let bit = 0; bit < 8; bit += 1) {
      crc = (crc >>> 1) ^ ((crc & 1) ? 0xedb88320 : 0)
    }
  }
  return (crc ^ 0xffffffff) >>> 0
}

function pngChunk(type, data) {
  const name = Buffer.from(type, 'ascii')
  const length = Buffer.alloc(4)
  length.writeUInt32BE(data.length)
  const checksum = Buffer.alloc(4)
  checksum.writeUInt32BE(crc32(Buffer.concat([name, data])))
  return Buffer.concat([length, name, data, checksum])
}

function decodePng(buffer) {
  if (!buffer.subarray(0, 8).equals(signature)) throw new Error('Logo source is not a PNG file')
  let width = 0, height = 0, bitDepth = 0, colorType = 0, interlace = 0, palette = null, transparency = null
  const idat = []
  for (let offset = 8; offset < buffer.length;) {
    const length = buffer.readUInt32BE(offset)
    const type = buffer.toString('ascii', offset + 4, offset + 8)
    const data = buffer.subarray(offset + 8, offset + 8 + length)
    if (type === 'IHDR') { width = data.readUInt32BE(0); height = data.readUInt32BE(4); bitDepth = data[8]; colorType = data[9]; interlace = data[12] }
    else if (type === 'PLTE') palette = Buffer.from(data)
    else if (type === 'tRNS') transparency = Buffer.from(data)
    else if (type === 'IDAT') idat.push(data)
    else if (type === 'IEND') break
    offset += length + 12
  }
  const sourceChannels = ({ 0: 1, 2: 3, 3: 1, 4: 2, 6: 4 })[colorType]
  if (!width || !height || bitDepth !== 8 || !sourceChannels || interlace !== 0) {
    throw new Error('Unsupported logo PNG format: ' + width + 'x' + height + ', bit depth ' + bitDepth + ', color type ' + colorType + ', interlace ' + interlace)
  }
  if (colorType === 3 && (!palette || palette.length < 3)) throw new Error('Indexed logo PNG is missing its color palette')
  const stride = width * sourceChannels
  const packed = inflateSync(Buffer.concat(idat))
  if (packed.length !== height * (stride + 1)) throw new Error('Unexpected PNG scanline data length')
  const sourcePixels = Buffer.alloc(height * stride)
  let sourceOffset = 0
  for (let y = 0; y < height; y += 1) {
    const filter = packed[sourceOffset++], rowOffset = y * stride, previousOffset = rowOffset - stride
    for (let x = 0; x < stride; x += 1) {
      const raw = packed[sourceOffset++]
      const left = x >= sourceChannels ? sourcePixels[rowOffset + x - sourceChannels] : 0
      const up = y > 0 ? sourcePixels[previousOffset + x] : 0
      const upperLeft = y > 0 && x >= sourceChannels ? sourcePixels[previousOffset + x - sourceChannels] : 0
      let predictor = 0
      if (filter === 1) predictor = left
      else if (filter === 2) predictor = up
      else if (filter === 3) predictor = Math.floor((left + up) / 2)
      else if (filter === 4) predictor = paeth(left, up, upperLeft)
      else if (filter !== 0) throw new Error('Unsupported PNG filter ' + filter)
      sourcePixels[rowOffset + x] = (raw + predictor) & 0xff
    }
  }
  if (colorType === 2) return { width, height, pixels: sourcePixels, channels: 3 }
  if (colorType === 6) return { width, height, pixels: sourcePixels, channels: 4 }
  const channels = colorType === 0 || colorType === 3 ? 3 : 4
  const pixels = Buffer.alloc(width * height * channels)
  for (let i = 0; i < width * height; i += 1) {
    const source = i * sourceChannels, target = i * channels
    if (colorType === 0) {
      pixels[target] = sourcePixels[source]; pixels[target + 1] = sourcePixels[source]; pixels[target + 2] = sourcePixels[source]
    } else if (colorType === 4) {
      pixels[target] = sourcePixels[source]; pixels[target + 1] = sourcePixels[source]; pixels[target + 2] = sourcePixels[source]; pixels[target + 3] = sourcePixels[source + 1]
    } else {
      const paletteIndex = sourcePixels[source], paletteOffset = paletteIndex * 3
      if (paletteOffset + 2 >= palette.length) throw new Error('Logo PNG contains an invalid palette index')
      pixels[target] = palette[paletteOffset]; pixels[target + 1] = palette[paletteOffset + 1]; pixels[target + 2] = palette[paletteOffset + 2]
      pixels[target + 3] = transparency && paletteIndex < transparency.length ? transparency[paletteIndex] : 255
    }
  }
  return { width, height, pixels, channels }
}

function removeOuterWhiteBackground({ width, height, pixels, channels }) {
  const count = width * height, candidate = new Uint8Array(count), transparent = new Uint8Array(count), queue = new Int32Array(count)
  for (let i = 0; i < count; i += 1) {
    const p = i * channels, alpha = channels === 4 ? pixels[p + 3] : 255
    if (alpha === 0) continue
    const red = pixels[p], green = pixels[p + 1], blue = pixels[p + 2]
    const min = Math.min(red, green, blue), max = Math.max(red, green, blue)
    if (min >= 16 && max - min <= 220) candidate[i] = 1
  }
  let head = 0, tail = 0
  const add = (index) => { if (candidate[index] && !transparent[index]) { transparent[index] = 1; queue[tail++] = index } }
  for (let x = 0; x < width; x += 1) { add(x); add((height - 1) * width + x) }
  for (let y = 0; y < height; y += 1) { add(y * width); add(y * width + width - 1) }
  while (head < tail) {
    const index = queue[head++], x = index % width, y = Math.floor(index / width)
    for (let dy = -1; dy <= 1; dy += 1) {
      const ny = y + dy
      if (ny < 0 || ny >= height) continue
      for (let dx = -1; dx <= 1; dx += 1) {
        if (dx === 0 && dy === 0) continue
        const nx = x + dx
        if (nx < 0 || nx >= width) continue
        add(ny * width + nx)
      }
    }
  }
  const rgba = Buffer.alloc(count * 4)
  let transparentCount = 0, opaqueCount = 0
  for (let i = 0; i < count; i += 1) {
    const src = i * channels, dst = i * 4
    const red = pixels[src], green = pixels[src + 1], blue = pixels[src + 2]
    const sourceAlpha = channels === 4 ? pixels[src + 3] : 255
    if (!transparent[i]) {
      rgba[dst] = red; rgba[dst + 1] = green; rgba[dst + 2] = blue; rgba[dst + 3] = sourceAlpha
      if (sourceAlpha > 0) opaqueCount += 1
      if (sourceAlpha < 255) transparentCount += 1
      continue
    }
    const min = Math.min(red, green, blue), alpha = Math.min(sourceAlpha, min >= 250 ? 0 : 255 - min)
    if (alpha === 0) {
      rgba[dst] = 0; rgba[dst + 1] = 0; rgba[dst + 2] = 0; rgba[dst + 3] = 0
      transparentCount += 1
      continue
    }
    rgba[dst] = Math.min(255, Math.round(((red - min) * 255) / alpha))
    rgba[dst + 1] = Math.min(255, Math.round(((green - min) * 255) / alpha))
    rgba[dst + 2] = Math.min(255, Math.round(((blue - min) * 255) / alpha))
    rgba[dst + 3] = alpha
    opaqueCount += 1
    if (alpha < 255) transparentCount += 1
  }
  if (!opaqueCount) throw new Error('Logo has no visible pixels')
  return { rgba, transparentCount, opaqueCount }
}

function encodeRgbaPng(width, height, rgba) {
  const stride = width * 4
  const scanlines = Buffer.alloc(height * (stride + 1))
  for (let y = 0; y < height; y += 1) {
    const target = y * (stride + 1)
    scanlines[target] = 0
    rgba.copy(scanlines, target + 1, y * stride, (y + 1) * stride)
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(width, 0)
  ihdr.writeUInt32BE(height, 4)
  ihdr[8] = 8
  ihdr[9] = 6
  ihdr[10] = 0
  ihdr[11] = 0
  ihdr[12] = 0
  return Buffer.concat([
    signature,
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', deflateSync(scanlines, { level: 9 })),
    pngChunk('IEND', Buffer.alloc(0)),
  ])
}

const source = await readFile(inputPath)
const decoded = decodePng(source)
const result = removeOuterWhiteBackground(decoded)
const output = encodeRgbaPng(decoded.width, decoded.height, result.rgba)
await writeFile(outputPath, output)
console.log('Generated transparent logo: ' + outputPath + ' (' + decoded.width + 'x' + decoded.height + '; ' + result.transparentCount + ' transparent/edge pixels; ' + output.length + ' bytes)')
