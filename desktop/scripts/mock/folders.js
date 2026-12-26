const PATH = "/panel/library-folders";

let folders = [{ path: "D:\\Library\\Classics", files: 12, bytes: 64e9 }];

const view = () => ({ folders, scanned: Math.floor(Date.now() / 1000) });

export const reads = { [PATH]: view };

export const changes = {
  [PATH]: ({ add, remove }) => {
    folders = add
      ? [...folders, { path: add, files: 0, bytes: 0 }]
      : folders.filter(({ path }) => path !== remove);
    return view();
  },
};
