// Optional offline OCR for one public product detail image. No network requests.
import Foundation
import Vision

let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
request.recognitionLanguages = ["zh-Hans", "en-US"]
request.usesLanguageCorrection = false
do {
    let image = FileHandle.standardInput.readDataToEndOfFile()
    try VNImageRequestHandler(data: image, options: [:]).perform([request])
    print((request.results ?? []).compactMap { $0.topCandidates(1).first?.string }.joined(separator: " "))
} catch {
    FileHandle.standardError.write(Data("Image recognition failed\n".utf8))
    exit(1)
}
