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

function decodeRgbPng(buffer) {
  if (!buffer.subarray(0, 8).equals(signature)) throw new Error('Logo source is not a PNG file')
  let width = 0
  let height = 0
  let bitDepth = 0
  let colorType = 0
  let interlace = 0
  const idat = []
  for (let offset = 8; offset < buffer.length;) {
    const length = buffer.readUInt32BE(offset)
    const type = buffer.toString('ascii', offset + 4, offset + 8)
    const data = buffer.subarray(offset + 8, offset + 8 + length)
    if (type === 'IHDR') {
      width = data.readUInt32BE(0)
      height = data.readUInt32BE(4)
      bitDepth = data[8]
      colorType = data[9]
      interlace = data[12]
    } else if (type === 'IDAT') {
      idat.push(data)
    } else if (type === 'IEND') {
      break
    }
    offset += length + 12
  }
  if (!width || !height || bitDepth !== 8 || colorType !== 2 || interlace !== 0) {
    throw new Error('Unsupported logo PNG format: ' + width + 'x' + height + ', bit depth ' + bitDepth + ', color type ' + colorType + ', interlace ' + interlace)
  }
  const channels = 3
  const stride = width * channels
  const packed = inflateSync(Buffer.concat(idat))
  if (packed.length !== height * (stride + 1)) throw new Error('Unexpected PNG scanline data length')
  const pixels = Buffer.alloc(height * stride)
  let sourceOffset = 0
  for (let y = 0; y < height; y += 1) {
    const filter = packed[sourceOffset++]
    const rowOffset = y * stride
    const previousOffset = rowOffset - stride
    for (let x = 0; x < stride; x += 1) {
      const raw = packed[sourceOffset++]
      const left = x >= channels ? pixels[rowOffset + x - channels] : 0
      const up = y > 0 ? pixels[previousOffset + x] : 0
      const upperLeft = y > 0 && x >= channels ? pixels[previousOffset + x - channels] : 0
      let predictor = 0
      if (filter === 1) predictor = left
      else if (filter === 2) predictor = up
      else if (filter === 3) predictor = Math.floor((left + up) / 2)
      else if (filter === 4) predictor = paeth(left, up, upperLeft)
      else if (filter !== 0) throw new Error('Unsupported PNG filter ' + filter)
      pixels[rowOffset + x] = (raw + predictor) & 0xff
    }
  }
  return { width, height, pixels }
}

function removeOuterWhiteBackground({ width, height, pixels }) {
  const count = width * height
  const candidate = new Uint8Array(count)
  const transparent = new Uint8Array(count)
  const queue = new Int32Array(count)
  for (let i = 0, p = 0; i < count; i += 1, p += 3) {
    const red = pixels[p]
    const green = pixels[p + 1]
    const blue = pixels[p + 2]
    const min = Math.min(red, green, blue)
    const max = Math.max(red, green, blue)
    if (min >= 16 && max - min <= 220) candidate[i] = 1
  }

  let head = 0
  let tail = 0
  const add = (index) => {
    if (candidate[index] && !transparent[index]) {
      transparent[index] = 1
      queue[tail++] = index
    }
  }
  for (let x = 0; x < width; x += 1) {
    add(x)
    add((height - 1) * width + x)
  }
  for (let y = 0; y < height; y += 1) {
    add(y * width)
    add(y * width + width - 1)
  }
  while (head < tail) {
    const index = queue[head++]
    const x = index % width
    const y = Math.floor(index / width)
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
  let transparentCount = 0
  let opaqueCount = 0
  for (let i = 0, src = 0, dst = 0; i < count; i += 1, src += 3, dst += 4) {
    const red = pixels[src]
    const green = pixels[src + 1]
    const blue = pixels[src + 2]
    if (!transparent[i]) {
      rgba[dst] = red
      rgba[dst + 1] = green
      rgba[dst + 2] = blue
      rgba[dst + 3] = 255
      opaqueCount += 1
      continue
    }
    const min = Math.min(red, green, blue)
    const alpha = min >= 250 ? 0 : 255 - min
    if (alpha === 0) {
      rgba[dst] = 0
      rgba[dst + 1] = 0
      rgba[dst + 2] = 0
      rgba[dst + 3] = 0
      transparentCount += 1
      continue
    }
    rgba[dst] = Math.min(255, Math.round(((red - min) * 255) / alpha))
    rgba[dst + 1] = Math.min(255, Math.round(((green - min) * 255) / alpha))
    rgba[dst + 2] = Math.min(255, Math.round(((blue - min) * 255) / alpha))
    rgba[dst + 3] = alpha
    if (alpha === 255) opaqueCount += 1
    else transparentCount += 1
  }
  if (!transparentCount || !opaqueCount) throw new Error('Background removal did not produce both transparent and visible pixels')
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
const decoded = decodeRgbPng(source)
const result = removeOuterWhiteBackground(decoded)
const output = encodeRgbaPng(decoded.width, decoded.height, result.rgba)
await writeFile(outputPath, output)
console.log('Generated transparent logo: ' + outputPath + ' (' + decoded.width + 'x' + decoded.height + '; ' + result.transparentCount + ' transparent/edge pixels; ' + output.length + ' bytes)')
