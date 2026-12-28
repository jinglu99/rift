import { avatarSide } from '@shared/avatar';
import {
  isImageFile,
  MAX_IMAGE_BYTES,
  validateFileInput,
} from '@shared/attachments';
import * as DocumentPicker from 'expo-document-picker';
import { File, Paths } from 'expo-file-system';
import { ImageManipulator, SaveFormat } from 'expo-image-manipulator';
import * as ImagePicker from 'expo-image-picker';
import { Platform } from 'react-native';

import type { LocalFile } from './client';

// What the user picked, and why some of it cannot be sent.
export type Picked = { files: LocalFile[]; errors: string[] };

const none: Picked = { files: [], errors: [] };

const sizeOf = (uri: string) => {
  try {
    return new File(uri).size ?? 0;
  } catch {
    return 0;
  }
};

// dropFile deletes a copy the pickers made; what is not one of theirs stays.
export function dropFile(uri: string) {
  if (!uri.includes('/cache/') && !uri.includes('/Caches/')) return;
  try {
    new File(uri).delete();
  } catch {
    // Already gone, or the system's to clean up.
  }
}

let copies = 0;

// copyOf keeps bytes as a file of the phone for a moment, to be sent on; dropFile takes it away again.
export function copyOf(
  name: string,
  mime: string,
  bytes: Uint8Array,
): LocalFile {
  const file = new File(Paths.cache, `quoted-${Date.now()}-${++copies}`);
  file.create();
  file.writeSync(bytes);
  return { uri: file.uri, name, mime, size: bytes.length };
}

// A camera makes pictures larger than a message takes, and more detailed than a model looks at.
const LONGEST = 2600;

// What an Agent can look at; an iPhone or iPad takes its photos as HEIC.
const SEEN = /^image\/(png|jpeg|gif|webp)$/;

async function toJpeg(
  a: ImagePicker.ImagePickerAsset,
  name: string,
): Promise<LocalFile> {
  const context = ImageManipulator.manipulate(a.uri);
  if (Math.max(a.width, a.height) > LONGEST)
    context.resize(
      a.width > a.height ? { width: LONGEST } : { height: LONGEST },
    );
  const image = await context.renderAsync();
  const out = await image.saveAsync({ compress: 0.8, format: SaveFormat.JPEG });
  dropFile(a.uri);
  return {
    uri: out.uri,
    name: `${name.replace(/\.[^.]*$/, '')}.jpg`,
    mime: 'image/jpeg',
    size: sizeOf(out.uri),
  };
}

const two = (n: number) => String(n).padStart(2, '0');

function imageName(a: ImagePicker.ImagePickerAsset, i: number): string {
  if (a.fileName) return a.fileName;
  const now = new Date();
  const time = [now.getHours(), now.getMinutes(), now.getSeconds()].map(two);
  const ext = a.mimeType?.split('/')[1]?.replace('jpeg', 'jpg') ?? 'jpg';
  return `照片-${time.join('')}${i ? `-${i + 1}` : ''}.${ext}`;
}

async function images(got: ImagePicker.ImagePickerResult): Promise<Picked> {
  if (got.canceled) return none;
  const out: Picked = { files: [], errors: [] };
  for (const [i, a] of got.assets.entries()) {
    const name = imageName(a, i);
    let file: LocalFile = {
      uri: a.uri,
      name,
      mime: a.mimeType ?? 'image/jpeg',
      size: a.fileSize ?? sizeOf(a.uri),
    };
    if (file.size > MAX_IMAGE_BYTES || !SEEN.test(file.mime)) {
      try {
        file = await toJpeg(a, name);
      } catch {
        // Its size then says why it cannot be sent.
      }
    }
    check(file, out);
  }
  return out;
}

function check(file: LocalFile, out: Picked) {
  const bad = validateFileInput(file.name, file.size, file.mime);
  if (bad) {
    out.errors.push(bad);
    dropFile(file.uri);
  } else out.files.push(file);
}

export async function takePhoto(): Promise<Picked> {
  const may = await ImagePicker.requestCameraPermissionsAsync();
  if (!may.granted)
    return {
      files: [],
      errors: ['没有相机权限，请在系统设置里允许 Rift 使用相机'],
    };
  return images(await ImagePicker.launchCameraAsync({ mediaTypes: 'images' }));
}

export async function pickImages(limit: number): Promise<Picked> {
  return images(
    await ImagePicker.launchImageLibraryAsync({
      mediaTypes: 'images',
      allowsMultipleSelection: limit > 1,
      selectionLimit: limit,
      orderedSelection: true,
    }),
  );
}

// pickAvatar is a square the user picked, small enough to be kept with a boss's settings, in base64; undefined when they
// picked none.
export async function pickAvatar(): Promise<string | undefined> {
  const got = await ImagePicker.launchImageLibraryAsync({
    mediaTypes: 'images',
    allowsEditing: true,
    aspect: [1, 1],
  });
  const a = got.canceled ? undefined : got.assets[0];
  if (!a) return undefined;
  const side = Math.min(a.width, a.height);
  const image = await ImageManipulator.manipulate(a.uri)
    // What the system let through may still not be a square.
    .crop({
      originX: Math.floor((a.width - side) / 2),
      originY: Math.floor((a.height - side) / 2),
      width: side,
      height: side,
    })
    .resize({ width: avatarSide, height: avatarSide })
    .renderAsync();
  const out = await image.saveAsync({
    base64: true,
    compress: 0.85,
    format: SaveFormat.JPEG,
  });
  dropFile(a.uri);
  dropFile(out.uri);
  return out.base64;
}

export async function pickFiles(): Promise<Picked> {
  const got = await DocumentPicker.getDocumentAsync({ multiple: true });
  if (got.canceled) return none;
  const out: Picked = { files: [], errors: [] };
  for (const a of got.assets)
    check(
      {
        uri: a.uri,
        name: a.name,
        mime: a.mimeType ?? '',
        size: a.size ?? sizeOf(a.uri),
      },
      out,
    );
  return out;
}

// lostPhoto is what the camera took while Android had ended the app to make room for it.
export async function lostPhoto(): Promise<Picked> {
  if (Platform.OS !== 'android') return none;
  const got = await ImagePicker.getPendingResultAsync();
  return got && 'canceled' in got ? images(got) : none;
}

export const isImage = (f: { name: string; mime: string }) =>
  isImageFile(f.name, f.mime);
