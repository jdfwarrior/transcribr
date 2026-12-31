# Transcribr

Generate English subtitles for a video on your Mac. Transcribr listens to the audio with [Cohere Transcribe 2 Nano](https://huggingface.co/CohereLabs/cohere-transcribe-2.0-nano) and saves a timed SRT file next to the original video.

```sh
transcribr "/Movies/Example (2025).mkv"
```

```text
/Movies/
├── Example (2025).mkv
└── Example (2025).en.srt
```

**Everything runs offline.** The standalone executable includes the model, speech engine, FFmpeg and FFprobe. No API key, runtime downloads or separate model setup are required. Your video, audio tracks and embedded subtitles stay unchanged.

## Install

The release build targets **Apple Silicon Macs running macOS 15 or newer**. Once the first [release](https://github.com/jdfwarrior/transcribr/releases) is available, install from this repository's [Homebrew tap](https://docs.brew.sh/Taps).

```sh
brew tap jdfwarrior/transcribr https://github.com/jdfwarrior/transcribr.git
brew install jdfwarrior/transcribr/transcribr
transcribr --version
```

To update, run `brew update && brew upgrade jdfwarrior/transcribr/transcribr`.

For manual installation, download the Darwin ARM64 archive and `SHA256SUMS` from the same release. In the download directory, run `shasum -a 256 -c SHA256SUMS`, extract the verified archive and put the `transcribr` executable on your `PATH`. You can also [build locally](#build-from-source).

## Examples

Put options before the video path. Quote paths that contain spaces.

```sh
# Transcribe the English audio in a single pass.
transcribr "Episode 01.mp4"

# Give dialogue under music or effects another listen.
transcribr --thorough "Action Movie.mkv"

# Mask profanity in the subtitles, leaving the soundtrack untouched.
transcribr --thorough --censor "Family Movie.mov"

# Use the second audio track and replace an existing .en.srt file.
transcribr --audio 1 --overwrite "Episode 01.mp4"
```

### What the subtitles look like

This example shows the same line before and after running with `--censor`.

```text
1
00:00:04,120 --> 00:00:06,300
Where the hell are my keys?
```

```text
1
00:00:04,120 --> 00:00:06,300
Where the **** are my keys?
```

Transcribr uses word timestamps, pauses and punctuation to group speech into captions. It aims for at most two lines of 42 characters each and up to six seconds per caption.

### Customize the words to mask

`--censor` uses the [built-in list](words.txt), including “damn” and “hell.” Use `--words` to enable censorship with a replacement list. Each matched word becomes `****`, including each word in a matched phrase.

```sh
printf '%s\n' 'damn' 'hell' 'son of a bitch' > my-words.txt
transcribr --words my-words.txt "Episode 02.mkv"
```

Use one word or phrase per line. Matching ignores case, treats hyphens as separators and preserves surrounding punctuation. “Shell” and “he’ll” do not match “hell.” Phrases can cross a caption break, with up to one second between words. Use `#` for comments.

### Process a directory

This example processes MKV and MP4 files in the current directory, skipping videos that already have an English SRT file.

```sh
find . -maxdepth 1 -type f \( -iname '*.mkv' -o -iname '*.mp4' \) -exec sh -c '
  for video do
    [ -e "${video%.*}.en.srt" ] || transcribr --thorough "$video"
  done
' sh {} +
```

## Options

| Option | Effect |
| --- | --- |
| `--thorough` | Combine multiple passes for difficult dialogue. |
| `--censor` | Mask words and phrases from the built-in list. |
| `--words FILE` | Mask words using a custom UTF-8 text file. |
| `--audio N` | Choose an audio track by index, starting at 0. |
| `--overwrite` | Replace an existing subtitle file after successful transcription. |
| `--help` | Show usage and options. |
| `--version` | Print the installed version. |
| `--licenses` | Print third-party notices for the bundled components. |

### How thorough mode works

By default, Transcribr listens to the full mix once. With `--thorough`, it runs the following passes and combines them into one transcript.

1. **Full mix** captures speech from all channels of the selected track.
2. **Front center** isolates the dialogue channel when the layout identifies one, as in many 5.1 and 7.1 tracks. Mono and stereo skip this step.
3. **Shifted full mix** changes the transcription boundaries and overlaps windows by two seconds to give words near a cut different context.

Transcribr aligns matching words by time, fills gaps and favors the center channel when the two full mixes disagree. Censorship runs on the combined transcript. Extra passes take longer and can still mishear dialogue. Review the result when accuracy or profanity filtering matters.

### Troubleshooting

- **Wrong language or commentary track** — Transcribr prefers English, then untagged audio. The default track wins ties. Use `--audio 0` for the first audio track or `--audio 1` for the second. Recognition always uses English.
- **Output already exists** — Keep the existing SRT or pass `--overwrite`. If no speech is recognized, the command reports an error and leaves existing subtitles in place.
- **Low disk space** — Allow roughly 600 MB of temporary space per running process for the unpacked model and tools. Transcribr removes them on normal exit.
- **Using Transcribr in a script** — Progress goes to stderr. A successful run prints the absolute subtitle path to stdout.

## Build from source

Install Xcode Command Line Tools, Go 1.24 or newer and CMake. From the repository root, run

```sh
brew install go cmake
make build
./dist/transcribr --help
./dist/transcribr --thorough "/Movies/Example (2025).mkv"
```

The first build downloads and verifies the [Q8_0 model](https://huggingface.co/handy-computer/cohere-transcribe-2.0-nano-gguf), [transcribe.cpp](https://github.com/handy-computer/transcribe.cpp/tree/v0.6.0) and [FFmpeg](https://ffmpeg.org/download.html) source archives. Later builds reuse them. Use `make build` on a fresh checkout so the executable includes all of its dependencies.

### Test and package locally

```sh
brew install ffmpeg
make check
make smoke
make package VERSION=0.1.0
```

- `make check` runs Go tests, vet, formatting and shell syntax checks. Media tests use FFmpeg and FFprobe when installed.
- `make smoke` tests the standalone binary with real speech in a generated 5.1 video, custom word masking and silent audio.
- `make package` builds and runs the smoke test, then writes the archive, SHA-256 checksum and candidate Homebrew formula under `dist/`. It publishes nothing.

## Publish a release

Maintainers can use the GitHub CLI with an account that can push code and workflows to `jdfwarrior/transcribr`. Start from a clean, committed `main` branch. Allow GitHub Actions to write releases and push the formula to `main`.

```sh
gh auth login
make publish                # Create the public GitHub repo if needed and push main
make release VERSION=0.1.0  # Push main and start the release workflow
```

The [release workflow](.github/workflows/release.yml) tests and packages the binary on Apple Silicon, publishes the archive, checksum and matching FFmpeg source on GitHub Releases, then commits `Formula/transcribr.rb` to this repository. The tap and the CLI share one repository.

Follow the workflow link printed by `make release`. After it succeeds, run `git pull --ff-only` to bring the generated formula into your checkout. For the next release, commit your changes and run `make release VERSION=0.1.1` with a higher version number.

## Automatic Apple Silicon builds

Every branch or tag push runs checks, builds the standalone executable on macOS 15 ARM64, and tests it with real speech. You can also start a build with **Run workflow**. Pull request runs perform checks only.

Open [Apple Silicon build](https://github.com/jdfwarrior/transcribr/actions/workflows/test.yml), select the successful run for your commit, and download **transcribr-darwin-arm64** under **Artifacts**. Builds are kept for seven days. The executable reports `dev-` followed by the first 12 characters of the commit SHA.

Unzip the artifact, then run these commands from its `dist` directory.

```sh
shasum -a 256 -c SHA256SUMS
tar -xzf transcribr-darwin-arm64.tar.gz
./transcribr --version
```

Use `make release VERSION=0.1.0` with the next version for a permanent GitHub release and Homebrew update.
