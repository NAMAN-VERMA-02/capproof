# Troubleshooting

This page covers the problems people most often hit when running capproof, verifying a capture or reading a score. For the method, commands and honesty notes, see the [README](../README.md).

## A score looks wrong

Read the score as provenance weighted evidence, not as a verdict. Scores run from 0 to 100 and every point comes with a printed reason, so start from the reasons rather than the total.

Common reasons for a surprising score:

- The file was re-encoded. A screenshot, a resized copy or a photo of a screen destroys the container metadata that capproof reads, so the provenance grade falls even when the image itself is genuine.
- The capture chain is incomplete. A proof that cannot show where the file came from earns fewer points than one that can.
- The score is being compared across different questions. Two scores are only comparable when they grade the same claim about the same file.

Include the printed reasons, the file type and how the file reached you when you report a scoring problem. Do not share private images to demonstrate it.

## The demo does not run

Run the no key demo from the README first. It needs no network and no credentials, so it separates an installation problem from a capture problem. If the demo fails, include your operating system, Go version, the exact command and the full error output.

## My file type is not recognised

Note the file extension, how the file was produced and which command you ran. A renamed file keeps its original container, so check that the extension matches the real format before reporting it. A small synthetic file that reproduces the problem is more useful than a private capture.

## Verification disagrees with another tool

Different tools answer different questions. capproof grades provenance evidence for a capture. If another tool reports a different result, include both outputs and say which claim each one is grading, for example origin, editing history or content authenticity.

## Still stuck

Open an issue with your operating system, Go version, capproof version or commit, the exact command, a small input that reproduces the problem, the output you got and the output you expected. Remove private images, locations and other personal details before posting. For security problems, follow [SECURITY.md](../SECURITY.md). To contribute, read [CONTRIBUTING.md](../CONTRIBUTING.md).
